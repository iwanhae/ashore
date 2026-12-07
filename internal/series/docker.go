package series

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

// Client reads the Docker Engine API over a Unix socket.
type Client struct {
	socket string
	http   *http.Client
}

func NewClient(socket string) *Client {
	return &Client{
		socket: socket,
		http: &http.Client{
			Transport: &http.Transport{
				DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
					return (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "unix", socket)
				},
			},
		},
	}
}

type listed struct {
	ID    string    `json:"Id"`
	Names []string  `json:"Names"`
	State string    `json:"State"`
	Ports []portMap `json:"Ports"`
}

// portMap is one entry of /containers/json Ports. Entries without a
// PublicPort are exposed inside the sandbox only, not forwarded to the Mac.
type portMap struct {
	Private int    `json:"PrivatePort"`
	Public  int    `json:"PublicPort"`
	Type    string `json:"Type"`
}

type statsBody struct {
	CPU struct {
		Usage struct {
			Total uint64 `json:"total_usage"`
		} `json:"cpu_usage"`
		System uint64 `json:"system_cpu_usage"`
		Online int    `json:"online_cpus"`
	} `json:"cpu_stats"`
	Mem struct {
		Usage float64            `json:"usage"`
		Stats map[string]float64 `json:"stats"`
	} `json:"memory_stats"`
	Networks map[string]struct {
		Rx uint64 `json:"rx_bytes"`
		Tx uint64 `json:"tx_bytes"`
	} `json:"networks"`
}

// maxParallel bounds the concurrent stats requests in one poll.
const maxParallel = 8

// statsTimeout bounds one stats request. With one-shot=1 the daemon skips its
// 1-second precpu_stats wait (State.Observe computes deltas from previous
// polls), but the budget stays generous so slow daemon responses still succeed.
const statsTimeout = 4 * time.Second

// Poll lists running containers and reads one stats sample for each.
// Stats requests use stream=0&one-shot=1 to skip the daemon's 1-second
// precpu_stats wait (State.Observe computes deltas from previous polls) and
// run in parallel to keep polls fast when many containers are running.
func (c *Client) Poll(ctx context.Context) ([]Sample, error) {
	refs, err := c.list(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Sample, len(refs))
	sem := make(chan struct{}, maxParallel)
	var wg sync.WaitGroup
	for i, ref := range refs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				out[i] = Sample{ID: ref.ID, Name: ref.Name, Ports: ref.ports, Missing: true}
				return
			}
			reqCtx, cancel := context.WithTimeout(ctx, statsTimeout)
			defer cancel()
			sm, err := c.stats(reqCtx, ref.ID, ref.Name)
			if err != nil {
				out[i] = Sample{ID: ref.ID, Name: ref.Name, Ports: ref.ports, Missing: true}
				return
			}
			sm.Ports = ref.ports
			out[i] = sm
		}()
	}
	wg.Wait()
	return out, nil
}

type ref struct {
	ID, Name string
	ports    []uint16
}

func (c *Client) list(ctx context.Context) ([]ref, error) {
	reqCtx, cancel := context.WithTimeout(ctx, statsTimeout)
	defer cancel()
	var body []listed
	if err := c.get(reqCtx, "/containers/json", &body); err != nil {
		return nil, err
	}
	out := make([]ref, 0, len(body))
	for _, item := range body {
		if item.State != "" && item.State != "running" {
			continue
		}
		name := ""
		if len(item.Names) > 0 {
			name = strings.TrimPrefix(item.Names[0], "/")
		}
		if name == "" {
			name = shortID(item.ID)
		}
		out = append(out, ref{ID: item.ID, Name: name, ports: publicPorts(item.Ports)})
	}
	return out, nil
}

// publicPorts returns the unique, ascending forwarded host ports from a
// container's port list. Docker emits one entry per bind address (for example
// 0.0.0.0 and :: for a dual-stack publish) in unspecified order.
func publicPorts(raw []portMap) []uint16 {
	var ports []uint16
	for _, p := range raw {
		if p.Public > 0 && p.Public <= 65535 {
			ports = append(ports, uint16(p.Public))
		}
	}
	if len(ports) == 0 {
		return nil
	}
	slices.Sort(ports)
	return slices.Compact(ports)
}

func (c *Client) stats(ctx context.Context, id, name string) (Sample, error) {
	var body statsBody
	if err := c.get(ctx, "/containers/"+id+"/stats?stream=0&one-shot=1", &body); err != nil {
		return Sample{}, err
	}
	sm := Sample{
		ID: id, Name: name,
		CPUTotal: body.CPU.Usage.Total,
		SysTotal: body.CPU.System,
		Online:   body.CPU.Online,
		MemOK:    body.Mem.Usage > 0 || body.Mem.Stats != nil,
		NetOK:    body.Networks != nil,
	}
	sm.Mem = memoryUsage(body.Mem.Usage, body.Mem.Stats)
	for _, n := range body.Networks {
		sm.Rx += n.Rx
		sm.Tx += n.Tx
	}
	return sm, nil
}

func memoryUsage(usage float64, stats map[string]float64) float64 {
	if stats == nil {
		return usage
	}
	if v, ok := stats["total_inactive_file"]; ok && v < usage {
		return usage - v
	}
	if v, ok := stats["inactive_file"]; ok && v < usage {
		return usage - v
	}
	return usage
}

// StopContainer stops a running container via the Docker Engine API.
func (c *Client) StopContainer(ctx context.Context, id string) error {
	if id == "" {
		return fmt.Errorf("docker stop: container id is empty")
	}
	return c.post(ctx, "/containers/"+url.PathEscape(id)+"/stop")
}

// RestartContainer restarts a container via the Docker Engine API.
func (c *Client) RestartContainer(ctx context.Context, id string) error {
	if id == "" {
		return fmt.Errorf("docker restart: container id is empty")
	}
	return c.post(ctx, "/containers/"+url.PathEscape(id)+"/restart")
}

func (c *Client) post(ctx context.Context, path string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://docker"+path, nil)
	if err != nil {
		return err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNoContent || res.StatusCode == http.StatusNotModified {
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 256))
		return nil
	}
	snippet, _ := io.ReadAll(io.LimitReader(res.Body, 256))
	if msg := strings.TrimSpace(string(snippet)); msg != "" {
		return fmt.Errorf("docker %s: %s: %s", path, res.Status, msg)
	}
	return fmt.Errorf("docker %s: %s", path, res.Status)
}

func (c *Client) get(ctx context.Context, path string, dest any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker"+path, nil)
	if err != nil {
		return err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		snippet, _ := io.ReadAll(io.LimitReader(res.Body, 256))
		return fmt.Errorf("docker %s: %s: %s", path, res.Status, strings.TrimSpace(string(snippet)))
	}
	return json.NewDecoder(res.Body).Decode(dest)
}

func shortID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}
