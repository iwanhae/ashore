package series

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"ashore/internal/k8s"
)

const k8sRequestTimeout = 5 * time.Second

// K8sModel is the JSON document the menu panel draws for the Kubernetes tab.
type K8sModel struct {
	State      string       `json:"state"`
	Error      string       `json:"error,omitempty"`
	Version    string       `json:"version,omitempty"`
	Port       int          `json:"port,omitempty"`
	NetEnabled bool         `json:"netEnabled,omitempty"`
	ReadyPods  int          `json:"readyPods"`
	TotalPods  int          `json:"totalPods"`
	CPU        string       `json:"cpu"`
	Mem        string       `json:"mem"`
	CPUH       []any        `json:"cpuH"`
	MemH       []any        `json:"memH"`
	Services   []ServiceRow `json:"services,omitempty"`
	Pods       []PodRow     `json:"pods"`
}

// ServiceRow is one exposed Kubernetes Service shown in the menu panel.
type ServiceRow struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	Type      string `json:"type"`
	Address   string `json:"address"`
	URL       string `json:"url,omitempty"`
	Ports     []int  `json:"ports,omitempty"`
	System    bool   `json:"system,omitempty"`
}

// PodRow is one pod line with current values plus 100-point histories.
type PodRow struct {
	UID       string `json:"uid,omitempty"`
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	Status    string `json:"status"`
	Health    string `json:"health"` // "ok", "warn", "err", "done"
	Ready     string `json:"ready"`  // e.g. "1/1"
	Restarts  int    `json:"restarts,omitempty"`
	System    bool   `json:"system,omitempty"`
	CPU       string `json:"cpu"`
	Mem       string `json:"mem"`
	CPUH      []any  `json:"cpuH"`
	MemH      []any  `json:"memH"`
}

// PodSample is one pod's status and resource usage at a single poll.
type PodSample struct {
	UID        string
	Name       string
	Namespace  string
	Status     string
	Health     string // "ok", "warn", "err", "done"
	ReadyCount int
	TotalCount int
	Restarts   int
	System     bool
	CPUMilli   float64
	CPUOK      bool
	MemBytes   float64
	MemOK      bool
}

// K8sSnapshot is the result of one K8sClient.Poll call.
type K8sSnapshot struct {
	Version  string
	Port     int
	Pods     []PodSample
	Services []ServiceRow
}

// K8sClient reads pods, nodes, and pod metrics from the Kubernetes API server.
type K8sClient struct {
	baseURL string
	port    int
	http    *http.Client
}

// NewK8sClient builds a K8sClient for https://127.0.0.1:<port> using the TLS
// credentials in kubeconfigPath.
func NewK8sClient(kubeconfigPath string, port int) (*K8sClient, error) {
	if port <= 0 {
		return nil, fmt.Errorf("k8s port must be positive")
	}
	hc, err := k8s.NewHTTPClient(kubeconfigPath, k8sRequestTimeout)
	if err != nil {
		return nil, err
	}
	return &K8sClient{
		baseURL: fmt.Sprintf("https://127.0.0.1:%d", port),
		port:    port,
		http:    hc,
	}, nil
}

func newK8sClientWithHTTP(baseURL string, hc *http.Client) *K8sClient {
	trimmed := strings.TrimRight(baseURL, "/")
	port := 0
	if u, err := url.Parse(trimmed); err == nil && u.Port() != "" {
		if p, err := strconv.Atoi(u.Port()); err == nil {
			port = p
		}
	}
	return &K8sClient{
		baseURL: trimmed,
		port:    port,
		http:    hc,
	}
}

type k8sPodList struct {
	Items []k8sPod `json:"items"`
}

type k8sPod struct {
	Metadata struct {
		UID               string `json:"uid"`
		Name              string `json:"name"`
		Namespace         string `json:"namespace"`
		DeletionTimestamp string `json:"deletionTimestamp"`
	} `json:"metadata"`
	Spec struct {
		Containers []struct {
			Name string `json:"name"`
		} `json:"containers"`
	} `json:"spec"`
	Status struct {
		Phase                 string               `json:"phase"`
		Reason                string               `json:"reason"`
		InitContainerStatuses []k8sContainerStatus `json:"initContainerStatuses"`
		ContainerStatuses     []k8sContainerStatus `json:"containerStatuses"`
	} `json:"status"`
}

type k8sContainerStatus struct {
	Name         string `json:"name"`
	Ready        bool   `json:"ready"`
	RestartCount int    `json:"restartCount"`
	State        struct {
		Waiting *struct {
			Reason string `json:"reason"`
		} `json:"waiting"`
		Terminated *struct {
			Reason   string `json:"reason"`
			ExitCode int    `json:"exitCode"`
		} `json:"terminated"`
	} `json:"state"`
}

type k8sNodeList struct {
	Items []struct {
		Status struct {
			NodeInfo struct {
				KubeletVersion string `json:"kubeletVersion"`
			} `json:"nodeInfo"`
		} `json:"status"`
	} `json:"items"`
}

type k8sPodMetricsList struct {
	Items []struct {
		Metadata struct {
			Name      string `json:"name"`
			Namespace string `json:"namespace"`
		} `json:"metadata"`
		Containers []struct {
			Name  string `json:"name"`
			Usage struct {
				CPU    string `json:"cpu"`
				Memory string `json:"memory"`
			} `json:"usage"`
		} `json:"containers"`
	} `json:"items"`
}

type k8sServiceList struct {
	Items []struct {
		Metadata struct {
			Name      string `json:"name"`
			Namespace string `json:"namespace"`
		} `json:"metadata"`
		Spec struct {
			Type  string `json:"type"`
			Ports []struct {
				Protocol string `json:"protocol"`
				Port     int    `json:"port"`
			} `json:"ports"`
		} `json:"spec"`
	} `json:"items"`
}

type podUsage struct {
	cpuMilli float64
	cpuOK    bool
	memBytes float64
	memOK    bool
}

// Poll fetches pods (required), node version (best-effort), and pod metrics
// (best-effort) from the Kubernetes API server.
func (c *K8sClient) Poll(ctx context.Context) (K8sSnapshot, error) {
	var podList k8sPodList
	if err := c.getJSON(ctx, "/api/v1/pods", &podList); err != nil {
		return K8sSnapshot{}, err
	}

	version := ""
	var nodeList k8sNodeList
	if err := c.getJSON(ctx, "/api/v1/nodes", &nodeList); err == nil && len(nodeList.Items) > 0 {
		v := strings.TrimSpace(nodeList.Items[0].Status.NodeInfo.KubeletVersion)
		v, _, _ = strings.Cut(v, "+")
		version = v
	}

	usageByPod := map[string]podUsage{}
	var metricsList k8sPodMetricsList
	if err := c.getJSON(ctx, "/apis/metrics.k8s.io/v1beta1/pods", &metricsList); err == nil {
		for _, item := range metricsList.Items {
			var u podUsage
			for _, ctr := range item.Containers {
				if cpu, ok := parseK8sCPU(ctr.Usage.CPU); ok {
					u.cpuMilli += cpu
					u.cpuOK = true
				}
				if mem, ok := parseK8sMemory(ctr.Usage.Memory); ok {
					u.memBytes += mem
					u.memOK = true
				}
			}
			key := item.Metadata.Namespace + "/" + item.Metadata.Name
			usageByPod[key] = u
		}
	}

	pods := make([]PodSample, 0, len(podList.Items))
	for _, p := range podList.Items {
		total := len(p.Spec.Containers)
		if total == 0 {
			total = len(p.Status.ContainerStatuses)
		}
		ready := 0
		restarts := 0
		for _, cs := range p.Status.InitContainerStatuses {
			restarts += cs.RestartCount
		}
		for _, cs := range p.Status.ContainerStatuses {
			if cs.Ready {
				ready++
			}
			restarts += cs.RestartCount
		}
		status, health := podStatusAndHealth(p, ready, total)
		u := usageByPod[p.Metadata.Namespace+"/"+p.Metadata.Name]
		pods = append(pods, PodSample{
			UID:        p.Metadata.UID,
			Name:       p.Metadata.Name,
			Namespace:  p.Metadata.Namespace,
			Status:     status,
			Health:     health,
			ReadyCount: ready,
			TotalCount: total,
			Restarts:   restarts,
			System:     p.Metadata.Namespace == "kube-system",
			CPUMilli:   u.cpuMilli,
			CPUOK:      u.cpuOK,
			MemBytes:   u.memBytes,
			MemOK:      u.memOK,
		})
	}

	var services []ServiceRow
	var svcList k8sServiceList
	if err := c.getJSON(ctx, "/api/v1/services", &svcList); err == nil {
		for _, svc := range svcList.Items {
			ns := svc.Metadata.Namespace
			name := svc.Metadata.Name
			if ns == "" || name == "" || (ns == "default" && name == "kubernetes") {
				continue
			}
			if strings.EqualFold(svc.Spec.Type, "ExternalName") {
				continue
			}
			seenPort := map[int]bool{}
			var ports []int
			for _, sp := range svc.Spec.Ports {
				proto := strings.ToUpper(sp.Protocol)
				if proto != "" && proto != "TCP" {
					continue
				}
				if !isExposedServicePort(sp.Port) || seenPort[sp.Port] {
					continue
				}
				seenPort[sp.Port] = true
				ports = append(ports, sp.Port)
			}
			if len(ports) == 0 {
				continue
			}
			sort.Ints(ports)
			addr, rawURL := formatServiceAddress(name, ns, ports)
			isSys := ns == "kube-system" && !strings.EqualFold(svc.Spec.Type, "LoadBalancer")
			services = append(services, ServiceRow{
				Name:      name,
				Namespace: ns,
				Type:      svc.Spec.Type,
				Address:   addr,
				URL:       rawURL,
				Ports:     ports,
				System:    isSys,
			})
		}
	}

	return K8sSnapshot{
		Version:  version,
		Port:     c.port,
		Pods:     pods,
		Services: services,
	}, nil
}

func isExposedServicePort(port int) bool {
	if port == 80 || port == 443 {
		return true
	}
	return port >= 1024 && port <= 65535
}

func formatServiceAddress(name, namespace string, ports []int) (address, rawURL string) {
	host := name + "." + namespace + "." + k8s.LocalDomain
	if namespace == "default" {
		host = name + "." + k8s.LocalDomain
	}
	has80, has443 := false, false
	for _, p := range ports {
		if p == 80 {
			has80 = true
		} else if p == 443 {
			has443 = true
		}
	}
	switch {
	case has80:
		return host, "http://" + host
	case has443:
		return host, "https://" + host
	default:
		addr := fmt.Sprintf("%s:%d", host, ports[0])
		return addr, "http://" + addr
	}
}

// DeletePod deletes a pod in the given namespace. HTTP 2xx and 404 are treated
// as success.
func (c *K8sClient) DeletePod(ctx context.Context, namespace, name string) error {
	if namespace == "" || name == "" {
		return fmt.Errorf("k8s delete pod: namespace and name are required")
	}
	path := "/api/v1/namespaces/" + url.PathEscape(namespace) + "/pods/" + url.PathEscape(name)
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.baseURL+path, nil)
	if err != nil {
		return err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if (res.StatusCode >= 200 && res.StatusCode < 300) || res.StatusCode == http.StatusNotFound {
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 256))
		return nil
	}
	snippet, _ := io.ReadAll(io.LimitReader(res.Body, 256))
	if msg := strings.TrimSpace(string(snippet)); msg != "" {
		return fmt.Errorf("k8s DELETE %s: %s: %s", path, res.Status, msg)
	}
	return fmt.Errorf("k8s DELETE %s: %s", path, res.Status)
}

func (c *K8sClient) getJSON(ctx context.Context, path string, dest any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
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
		return fmt.Errorf("k8s GET %s: %s: %s", path, res.Status, strings.TrimSpace(string(snippet)))
	}
	return json.NewDecoder(res.Body).Decode(dest)
}

func podStatusAndHealth(p k8sPod, ready, total int) (string, string) {
	if p.Metadata.DeletionTimestamp != "" {
		return "Terminating", "warn"
	}

	warnStatus := ""
	checkStatuses := func(statuses []k8sContainerStatus, isInit bool) (string, bool) {
		for _, cs := range statuses {
			if cs.State.Waiting != nil && cs.State.Waiting.Reason != "" {
				r := cs.State.Waiting.Reason
				if isContainerErrorReason(r) {
					return r, true
				}
				if isContainerWarnReason(r) && warnStatus == "" {
					warnStatus = r
				}
			}
			if cs.State.Terminated != nil {
				if isInit && cs.State.Terminated.ExitCode == 0 {
					continue
				}
				r := cs.State.Terminated.Reason
				if isContainerErrorReason(r) {
					return r, true
				}
				if cs.State.Terminated.ExitCode != 0 && r != "" && r != "Completed" {
					return r, true
				}
			}
		}
		return "", false
	}

	if errReason, ok := checkStatuses(p.Status.InitContainerStatuses, true); ok {
		return errReason, "err"
	}
	if errReason, ok := checkStatuses(p.Status.ContainerStatuses, false); ok {
		return errReason, "err"
	}
	if warnStatus != "" {
		return warnStatus, "warn"
	}

	switch p.Status.Phase {
	case "Running":
		if ready == total && total > 0 {
			return "Running", "ok"
		}
		return "Running", "warn"
	case "Succeeded":
		return "Succeeded", "done"
	case "Failed":
		if p.Status.Reason != "" {
			return p.Status.Reason, "err"
		}
		return "Failed", "err"
	case "Pending":
		return "Pending", "warn"
	default:
		if p.Status.Phase != "" {
			return p.Status.Phase, "warn"
		}
		return "Unknown", "warn"
	}
}

func isContainerErrorReason(reason string) bool {
	switch reason {
	case "CrashLoopBackOff",
		"ImagePullBackOff",
		"ErrImagePull",
		"CreateContainerConfigError",
		"CreateContainerError",
		"InvalidImageName",
		"RunContainerError",
		"OOMKilled",
		"Error":
		return true
	}
	return false
}

func isContainerWarnReason(reason string) bool {
	switch reason {
	case "ContainerCreating", "PodInitializing":
		return true
	}
	return false
}

// parseK8sCPU parses a Kubernetes CPU quantity string (e.g. "25000000n",
// "500u", "12m", "1", "0.5") into millicores.
func parseK8sCPU(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	mult := 1000.0
	numStr := s
	switch s[len(s)-1] {
	case 'n':
		mult = 1e-6
		numStr = s[:len(s)-1]
	case 'u':
		mult = 1e-3
		numStr = s[:len(s)-1]
	case 'm':
		mult = 1.0
		numStr = s[:len(s)-1]
	}
	v, err := strconv.ParseFloat(numStr, 64)
	if err != nil || v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v * mult, true
}

// parseK8sMemory parses a Kubernetes memory quantity string (e.g. "128Ki",
// "256Mi", "1Gi", "512000") into bytes.
func parseK8sMemory(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	mult := 1.0
	numStr := s
	switch {
	case strings.HasSuffix(s, "Ki"):
		mult = 1024
		numStr = s[:len(s)-2]
	case strings.HasSuffix(s, "Mi"):
		mult = 1024 * 1024
		numStr = s[:len(s)-2]
	case strings.HasSuffix(s, "Gi"):
		mult = 1024 * 1024 * 1024
		numStr = s[:len(s)-2]
	case strings.HasSuffix(s, "Ti"):
		mult = 1024 * 1024 * 1024 * 1024
		numStr = s[:len(s)-2]
	case strings.HasSuffix(s, "Pi"):
		mult = 1024 * 1024 * 1024 * 1024 * 1024
		numStr = s[:len(s)-2]
	case strings.HasSuffix(s, "Ei"):
		mult = 1024 * 1024 * 1024 * 1024 * 1024 * 1024
		numStr = s[:len(s)-2]
	case strings.HasSuffix(s, "K") || strings.HasSuffix(s, "k"):
		mult = 1e3
		numStr = s[:len(s)-1]
	case strings.HasSuffix(s, "M"):
		mult = 1e6
		numStr = s[:len(s)-1]
	case strings.HasSuffix(s, "G"):
		mult = 1e9
		numStr = s[:len(s)-1]
	case strings.HasSuffix(s, "T"):
		mult = 1e12
		numStr = s[:len(s)-1]
	case strings.HasSuffix(s, "P"):
		mult = 1e15
		numStr = s[:len(s)-1]
	case strings.HasSuffix(s, "E"):
		mult = 1e18
		numStr = s[:len(s)-1]
	}
	v, err := strconv.ParseFloat(numStr, 64)
	if err != nil || v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v * mult, true
}

func formatMillicores(m float64, ok bool) string {
	if !ok {
		return "—"
	}
	if m < 0.5 {
		return "0m"
	}
	if m < 1000 {
		return fmt.Sprintf("%.0fm", m)
	}
	if m >= 10000 {
		return fmt.Sprintf("%.0f c", m/1000)
	}
	return fmt.Sprintf("%.1f c", m/1000)
}

type podTrack struct {
	cpu, mem Ring
}

// K8sState keeps per-pod and cluster-total 5-minute ring histories across polls.
type K8sState struct {
	byKey              map[string]*podTrack
	totalCPU, totalMem Ring
}

// Stop drops history and reports Kubernetes as stopped.
func (s *K8sState) Stop(port int) K8sModel {
	*s = K8sState{}
	return K8sModel{State: "stopped", Port: port}
}

// Starting reports that Kubernetes is starting. History is left untouched.
func (s *K8sState) Starting(port int) K8sModel {
	return K8sModel{State: "starting", Port: port}
}

// ResetBaseline inserts a gap into non-empty histories so waking from sleep
// preserves prior charts without bridging across the sleep interval.
func (s *K8sState) ResetBaseline() {
	for _, tr := range s.byKey {
		pushGap(&tr.cpu)
		pushGap(&tr.mem)
	}
	pushGap(&s.totalCPU)
	pushGap(&s.totalMem)
}

// Observe records one snapshot and returns the updated K8sModel.
func (s *K8sState) Observe(snap K8sSnapshot) K8sModel {
	if s.byKey == nil {
		s.byKey = map[string]*podTrack{}
	}
	seen := make(map[string]bool, len(snap.Pods))
	var cpuSum, memSum float64
	cpuOK, memOK := false, false
	readyPods := 0
	activePods := 0

	for _, p := range snap.Pods {
		key := podKey(p)
		seen[key] = true
		tr := s.byKey[key]
		if tr == nil {
			tr = &podTrack{}
			s.byKey[key] = tr
		}
		if p.CPUOK {
			tr.cpu.Push(p.CPUMilli)
			cpuSum += p.CPUMilli
			cpuOK = true
		} else {
			tr.cpu.Push(math.NaN())
		}
		if p.MemOK {
			tr.mem.Push(p.MemBytes)
			memSum += p.MemBytes
			memOK = true
		} else {
			tr.mem.Push(math.NaN())
		}
		if p.Health != "done" {
			activePods++
			if p.Health == "ok" {
				readyPods++
			}
		}
	}

	for k := range s.byKey {
		if !seen[k] {
			delete(s.byKey, k)
		}
	}

	if len(snap.Pods) == 0 {
		s.totalCPU.Push(0)
		s.totalMem.Push(0)
		cpuSum, memSum = 0, 0
		cpuOK, memOK = true, true
	} else {
		pushSum(&s.totalCPU, cpuSum, cpuOK)
		pushSum(&s.totalMem, memSum, memOK)
	}

	rows := make([]PodRow, 0, len(snap.Pods))
	for _, p := range snap.Pods {
		tr := s.byKey[podKey(p)]
		cpu, cOK := last(tr.cpu)
		mem, mOK := last(tr.mem)
		rows = append(rows, PodRow{
			UID:       p.UID,
			Name:      p.Name,
			Namespace: p.Namespace,
			Status:    p.Status,
			Health:    p.Health,
			Ready:     fmt.Sprintf("%d/%d", p.ReadyCount, p.TotalCount),
			Restarts:  p.Restarts,
			System:    p.System,
			CPU:       formatMillicores(cpu, cOK),
			Mem:       formatBytes(mem, mOK),
			CPUH:      tr.cpu.History(),
			MemH:      tr.mem.History(),
		})
	}

	sort.Slice(rows, func(i, j int) bool {
		if rows[i].System != rows[j].System {
			return !rows[i].System
		}
		if rows[i].Namespace != rows[j].Namespace {
			return rows[i].Namespace < rows[j].Namespace
		}
		if rows[i].Name != rows[j].Name {
			return rows[i].Name < rows[j].Name
		}
		return rows[i].UID < rows[j].UID
	})

	services := append([]ServiceRow(nil), snap.Services...)
	sort.Slice(services, func(i, j int) bool {
		if services[i].System != services[j].System {
			return !services[i].System
		}
		if services[i].Namespace != services[j].Namespace {
			return services[i].Namespace < services[j].Namespace
		}
		return services[i].Name < services[j].Name
	})

	return K8sModel{
		State:     "running",
		Version:   snap.Version,
		Port:      snap.Port,
		ReadyPods: readyPods,
		TotalPods: activePods,
		CPU:       formatMillicores(cpuSum, cpuOK),
		Mem:       formatBytes(memSum, memOK),
		CPUH:      s.totalCPU.History(),
		MemH:      s.totalMem.History(),
		Services:  services,
		Pods:      rows,
	}
}

func podKey(p PodSample) string {
	if p.UID != "" {
		return p.UID
	}
	return p.Namespace + "/" + p.Name
}
