package k8s

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"sync"

	"z.gfire.dev/gvx/pkg/gvx/control"
)

// LoadImage streams an image tar archive from the Ashore Docker Engine Unix
// socket directly into `k3s ctr images import -` inside the running k3s sandbox.
func LoadImage(ctx context.Context, dockerSocket, ctrlSocket, image string, stdout, stderr io.Writer) error {
	image = strings.TrimSpace(image)
	if image == "" {
		return fmt.Errorf("ashore k8s load: image name is empty")
	}

	resp, err := openDockerImageStream(ctx, dockerSocket, image)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	code, err := execInK8s(ctx, ctrlSocket, []string{
		"ctr",
		"--address", "/run/k3s/containerd/containerd.sock",
		"--namespace", "k8s.io",
		"images", "import",
		"--platform", "linux/" + runtime.GOARCH,
		"-",
	}, resp.Body, stdout, stderr)
	if err != nil {
		return fmt.Errorf("ashore k8s load %s: %w", image, err)
	}
	if code != 0 {
		return fmt.Errorf("ashore k8s load %s: ctr images import exited with status %d", image, code)
	}
	return nil
}

func openDockerImageStream(ctx context.Context, dockerSocket, image string) (*http.Response, error) {
	transport := &http.Transport{
		DialContext: func(dialCtx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(dialCtx, "unix", dockerSocket)
		},
	}
	client := &http.Client{Transport: transport}
	reqURL := "http://docker/images/" + url.PathEscape(image) + "/get"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ashore k8s load: connect to Docker engine (%s): %w", dockerSocket, err)
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusNotFound {
			return nil, fmt.Errorf("ashore k8s load: image %q not found in Ashore Docker engine", image)
		}
		msg := strings.TrimSpace(string(body))
		if msg != "" {
			return nil, fmt.Errorf("ashore k8s load: docker image export failed (%s): %s", resp.Status, msg)
		}
		return nil, fmt.Errorf("ashore k8s load: docker image export failed (%s)", resp.Status)
	}
	return resp, nil
}

func execInK8s(ctx context.Context, controlSocket string, argv []string, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	client, err := control.Dial(ctx, control.DialOptions{
		Endpoint:   controlSocket,
		ClientName: "ashore",
	})
	if err != nil {
		return -1, fmt.Errorf("connect to k8s control socket %s: %w", controlSocket, err)
	}
	defer client.Close()

	stream, err := client.OpenStream(ctx, control.MethodExecStart, control.ExecStartRequest{
		Argv:  argv,
		Stdin: stdin != nil,
	})
	if err != nil {
		return -1, err
	}
	defer stream.Close()

	var startResp control.ExecStartResponse
	if err := stream.WaitResponse(ctx, &startResp); err != nil {
		return -1, err
	}

	var outWG sync.WaitGroup
	outWG.Add(2)
	go func() {
		defer outWG.Done()
		dst := stdout
		if dst == nil {
			dst = io.Discard
		}
		_, _ = io.Copy(dst, stream.ChannelReader(ctx, control.ChannelStdout))
	}()
	go func() {
		defer outWG.Done()
		dst := stderr
		if dst == nil {
			dst = io.Discard
		}
		_, _ = io.Copy(dst, stream.ChannelReader(ctx, control.ChannelStderr))
	}()

	var stdinErrCh chan error
	if stdin != nil {
		stdinErrCh = make(chan error, 1)
		go func() {
			w := stream.ChannelWriter(ctx, control.ChannelStdin, false)
			_, copyErr := io.Copy(w, stdin)
			closeErr := w.Close()
			if copyErr != nil {
				stdinErrCh <- copyErr
				return
			}
			stdinErrCh <- closeErr
		}()
	}

	for {
		ev, err := stream.RecvEvent(ctx)
		if err != nil {
			stream.Close()
			outWG.Wait()
			return -1, err
		}
		if ev.Type != "exec.exit" {
			continue
		}
		var exitEv control.ExecExitEvent
		if err := json.Unmarshal(ev.Data, &exitEv); err != nil {
			stream.Close()
			outWG.Wait()
			return -1, fmt.Errorf("decode exec.exit: %w", err)
		}
		outWG.Wait()
		if stdinErrCh != nil {
			if err := <-stdinErrCh; err != nil && exitEv.ExitCode == 0 {
				return -1, err
			}
		}
		return exitEv.ExitCode, nil
	}
}
