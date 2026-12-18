package series

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParseK8sCPU(t *testing.T) {
	cases := []struct {
		in   string
		want float64
		ok   bool
	}{
		{"25000000n", 25, true},
		{"500u", 0.5, true},
		{"12m", 12, true},
		{"1", 1000, true},
		{"0.5", 500, true},
		{"1500m", 1500, true},
		{"0", 0, true},
		{"", 0, false},
		{"abc", 0, false},
		{"-5m", 0, false},
		{"10x", 0, false},
	}
	for _, tc := range cases {
		got, ok := parseK8sCPU(tc.in)
		if ok != tc.ok {
			t.Errorf("parseK8sCPU(%q) ok = %v, want %v", tc.in, ok, tc.ok)
			continue
		}
		if ok && math.Abs(got-tc.want) > 1e-6 {
			t.Errorf("parseK8sCPU(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestParseK8sMemory(t *testing.T) {
	cases := []struct {
		in   string
		want float64
		ok   bool
	}{
		{"128Ki", 128 * 1024, true},
		{"256Mi", 256 * 1024 * 1024, true},
		{"1Gi", 1024 * 1024 * 1024, true},
		{"1Ti", 1024 * 1024 * 1024 * 1024, true},
		{"512000", 512000, true},
		{"10K", 10_000, true},
		{"5M", 5_000_000, true},
		{"2G", 2_000_000_000, true},
		{"1T", 1_000_000_000_000, true},
		{"0", 0, true},
		{"", 0, false},
		{"abc", 0, false},
		{"-128Mi", 0, false},
		{"10Xi", 0, false},
	}
	for _, tc := range cases {
		got, ok := parseK8sMemory(tc.in)
		if ok != tc.ok {
			t.Errorf("parseK8sMemory(%q) ok = %v, want %v", tc.in, ok, tc.ok)
			continue
		}
		if ok && math.Abs(got-tc.want) > 1e-3 {
			t.Errorf("parseK8sMemory(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestFormatMillicores(t *testing.T) {
	cases := []struct {
		v    float64
		ok   bool
		want string
	}{
		{0, false, "—"},
		{0, true, "0m"},
		{0.4, true, "0m"},
		{12, true, "12m"},
		{999, true, "999m"},
		{1000, true, "1.0 c"},
		{1500, true, "1.5 c"},
		{10000, true, "10 c"},
		{12400, true, "12 c"},
	}
	for _, tc := range cases {
		if got := formatMillicores(tc.v, tc.ok); got != tc.want {
			t.Errorf("formatMillicores(%v, %v) = %q, want %q", tc.v, tc.ok, got, tc.want)
		}
	}
}

const testPodsJSON = `{
  "items": [
    {
      "metadata": {"uid": "uid-coredns", "name": "coredns-abc", "namespace": "kube-system"},
      "spec": {"containers": [{"name": "coredns"}]},
      "status": {
        "phase": "Running",
        "containerStatuses": [{"name": "coredns", "ready": true, "restartCount": 0}]
      }
    },
    {
      "metadata": {"uid": "uid-web", "name": "web-1", "namespace": "default"},
      "spec": {"containers": [{"name": "nginx"}, {"name": "sidecar"}]},
      "status": {
        "phase": "Running",
        "containerStatuses": [
          {"name": "nginx", "ready": true, "restartCount": 1},
          {"name": "sidecar", "ready": true, "restartCount": 2}
        ]
      }
    },
    {
      "metadata": {"uid": "uid-notready", "name": "api-1", "namespace": "default"},
      "spec": {"containers": [{"name": "api"}]},
      "status": {
        "phase": "Running",
        "containerStatuses": [{"name": "api", "ready": false, "restartCount": 0}]
      }
    },
    {
      "metadata": {"uid": "uid-crash", "name": "worker-1", "namespace": "default"},
      "spec": {"containers": [{"name": "worker"}]},
      "status": {
        "phase": "Running",
        "containerStatuses": [
          {
            "name": "worker",
            "ready": false,
            "restartCount": 5,
            "state": {"waiting": {"reason": "CrashLoopBackOff"}}
          }
        ]
      }
    },
    {
      "metadata": {"uid": "uid-pending", "name": "db-0", "namespace": "default"},
      "spec": {"containers": [{"name": "postgres"}]},
      "status": {"phase": "Pending"}
    },
    {
      "metadata": {"uid": "uid-job", "name": "migrate-1", "namespace": "default"},
      "spec": {"containers": [{"name": "migrate"}]},
      "status": {
        "phase": "Succeeded",
        "containerStatuses": [
          {
            "name": "migrate",
            "ready": false,
            "restartCount": 0,
            "state": {"terminated": {"reason": "Completed", "exitCode": 0}}
          }
        ]
      }
    }
  ]
}`

const testNodesJSON = `{
  "items": [
    {
      "status": {
        "nodeInfo": {"kubeletVersion": "v1.37.4+k3s1"}
      }
    }
  ]
}`

const testMetricsJSON = `{
  "items": [
    {
      "metadata": {"name": "coredns-abc", "namespace": "kube-system"},
      "containers": [
        {"name": "coredns", "usage": {"cpu": "25000000n", "memory": "128Mi"}}
      ]
    },
    {
      "metadata": {"name": "web-1", "namespace": "default"},
      "containers": [
        {"name": "nginx", "usage": {"cpu": "100m", "memory": "64Mi"}},
        {"name": "sidecar", "usage": {"cpu": "50m", "memory": "32Mi"}}
      ]
    }
  ]
}`

const testServicesJSON = `{
  "items": [
    {
      "metadata": {"name": "kubernetes", "namespace": "default"},
      "spec": {"type": "ClusterIP", "ports": [{"protocol": "TCP", "port": 443}]}
    },
    {
      "metadata": {"name": "ext-db", "namespace": "default"},
      "spec": {"type": "ExternalName", "ports": [{"protocol": "TCP", "port": 5432}]}
    },
    {
      "metadata": {"name": "web", "namespace": "default"},
      "spec": {"type": "ClusterIP", "ports": [{"protocol": "TCP", "port": 80}, {"protocol": "TCP", "port": 8080}]}
    },
    {
      "metadata": {"name": "api", "namespace": "staging"},
      "spec": {"type": "ClusterIP", "ports": [{"protocol": "TCP", "port": 3000}, {"protocol": "UDP", "port": 5353}]}
    },
    {
      "metadata": {"name": "traefik", "namespace": "kube-system"},
      "spec": {"type": "LoadBalancer", "ports": [{"protocol": "TCP", "port": 443}, {"protocol": "TCP", "port": 80}]}
    },
    {
      "metadata": {"name": "kube-dns", "namespace": "kube-system"},
      "spec": {"type": "ClusterIP", "ports": [{"protocol": "UDP", "port": 53}, {"protocol": "TCP", "port": 53}, {"protocol": "TCP", "port": 9153}]}
    }
  ]
}`

func TestK8sClientPoll_Full(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/pods":
			_, _ = w.Write([]byte(testPodsJSON))
		case "/api/v1/nodes":
			_, _ = w.Write([]byte(testNodesJSON))
		case "/apis/metrics.k8s.io/v1beta1/pods":
			_, _ = w.Write([]byte(testMetricsJSON))
		case "/api/v1/services":
			_, _ = w.Write([]byte(testServicesJSON))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := newK8sClientWithHTTP(srv.URL, srv.Client())
	snap, err := client.Poll(context.Background())
	if err != nil {
		t.Fatalf("Poll error: %v", err)
	}
	if snap.Version != "v1.37.4" {
		t.Errorf("Version = %q, want %q", snap.Version, "v1.37.4")
	}
	if len(snap.Pods) != 6 {
		t.Fatalf("len(Pods) = %d, want 6", len(snap.Pods))
	}

	byName := map[string]PodSample{}
	for _, p := range snap.Pods {
		byName[p.Name] = p
	}

	// coredns: kube-system, Running 1/1 -> ok, 25m CPU, 128Mi mem.
	cd := byName["coredns-abc"]
	if !cd.System || cd.Status != "Running" || cd.Health != "ok" {
		t.Errorf("coredns = %+v", cd)
	}
	if !cd.CPUOK || math.Abs(cd.CPUMilli-25) > 1e-6 {
		t.Errorf("coredns CPU = %v (ok=%v), want 25", cd.CPUMilli, cd.CPUOK)
	}
	if !cd.MemOK || cd.MemBytes != 128*1024*1024 {
		t.Errorf("coredns Mem = %v (ok=%v), want 128Mi", cd.MemBytes, cd.MemOK)
	}

	// web-1: multi-container summed (150m, 96Mi), 3 restarts, 2/2 ok.
	web := byName["web-1"]
	if web.System || web.Health != "ok" || web.ReadyCount != 2 || web.TotalCount != 2 || web.Restarts != 3 {
		t.Errorf("web-1 = %+v", web)
	}
	if !web.CPUOK || math.Abs(web.CPUMilli-150) > 1e-6 {
		t.Errorf("web-1 CPU = %v (ok=%v), want 150", web.CPUMilli, web.CPUOK)
	}
	if !web.MemOK || web.MemBytes != 96*1024*1024 {
		t.Errorf("web-1 Mem = %v (ok=%v), want 96Mi", web.MemBytes, web.MemOK)
	}

	// api-1: Running 0/1 -> warn.
	api := byName["api-1"]
	if api.Status != "Running" || api.Health != "warn" || api.ReadyCount != 0 || api.TotalCount != 1 {
		t.Errorf("api-1 = %+v", api)
	}

	// worker-1: CrashLoopBackOff -> err.
	worker := byName["worker-1"]
	if worker.Status != "CrashLoopBackOff" || worker.Health != "err" || worker.Restarts != 5 {
		t.Errorf("worker-1 = %+v", worker)
	}

	// db-0: Pending -> warn.
	db := byName["db-0"]
	if db.Status != "Pending" || db.Health != "warn" {
		t.Errorf("db-0 = %+v", db)
	}

	// migrate-1: Succeeded -> done.
	job := byName["migrate-1"]
	if job.Status != "Succeeded" || job.Health != "done" {
		t.Errorf("migrate-1 = %+v", job)
	}

	// Services: default/kubernetes and ExternalName excluded; 4 remaining.
	if len(snap.Services) != 4 {
		t.Fatalf("len(Services) = %d, want 4: %+v", len(snap.Services), snap.Services)
	}
	svcByKey := map[string]ServiceRow{}
	for _, s := range snap.Services {
		svcByKey[s.Namespace+"/"+s.Name] = s
	}
	if w, ok := svcByKey["default/web"]; !ok || w.Address != "web.ashore.local" || w.URL != "http://web.ashore.local" || w.System || len(w.Ports) != 2 {
		t.Errorf("default/web = %+v", w)
	}
	if a, ok := svcByKey["staging/api"]; !ok || a.Address != "api.staging.ashore.local:3000" || a.URL != "http://api.staging.ashore.local:3000" || a.System || len(a.Ports) != 1 || a.Ports[0] != 3000 {
		t.Errorf("staging/api = %+v", a)
	}
	if tr, ok := svcByKey["kube-system/traefik"]; !ok || tr.Address != "traefik.kube-system.ashore.local" || tr.URL != "http://traefik.kube-system.ashore.local" || tr.System {
		t.Errorf("kube-system/traefik = %+v (LoadBalancer in kube-system should not be hidden as system)", tr)
	}
	if dns, ok := svcByKey["kube-system/kube-dns"]; !ok || !dns.System || len(dns.Ports) != 1 || dns.Ports[0] != 9153 {
		t.Errorf("kube-system/kube-dns = %+v (port 53 should be filtered, System=true)", dns)
	}
}

func TestK8sClientPoll_Metrics503Fallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/pods":
			_, _ = w.Write([]byte(testPodsJSON))
		case "/api/v1/nodes":
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
		case "/apis/metrics.k8s.io/v1beta1/pods":
			http.Error(w, "metrics-server not ready", http.StatusServiceUnavailable)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := newK8sClientWithHTTP(srv.URL, srv.Client())
	snap, err := client.Poll(context.Background())
	if err != nil {
		t.Fatalf("Poll should succeed when metrics-server returns 503, got: %v", err)
	}
	if snap.Version != "" {
		t.Errorf("Version = %q, want empty when nodes fail", snap.Version)
	}
	if len(snap.Pods) != 6 {
		t.Fatalf("len(Pods) = %d, want 6", len(snap.Pods))
	}
	for _, p := range snap.Pods {
		if p.CPUOK || p.MemOK {
			t.Errorf("pod %s should have missing metrics, got CPUOK=%v MemOK=%v", p.Name, p.CPUOK, p.MemOK)
		}
	}
}

func TestK8sClientPoll_PodsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "apiserver down", http.StatusInternalServerError)
	}))
	defer srv.Close()

	client := newK8sClientWithHTTP(srv.URL, srv.Client())
	if _, err := client.Poll(context.Background()); err == nil {
		t.Fatal("expected error when /api/v1/pods returns 500")
	}
}

func TestK8sClientDeletePod(t *testing.T) {
	var gotMethod, gotPath string
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		w.WriteHeader(status)
		if status >= 400 {
			_, _ = w.Write([]byte("boom"))
		}
	}))
	defer srv.Close()

	client := newK8sClientWithHTTP(srv.URL, srv.Client())

	status = http.StatusOK
	if err := client.DeletePod(context.Background(), "default", "web-1"); err != nil {
		t.Fatalf("DeletePod 200 error: %v", err)
	}
	if gotMethod != http.MethodDelete || gotPath != "/api/v1/namespaces/default/pods/web-1" {
		t.Errorf("request = %s %s", gotMethod, gotPath)
	}

	status = http.StatusNotFound
	if err := client.DeletePod(context.Background(), "default", "gone"); err != nil {
		t.Fatalf("DeletePod 404 should succeed, got: %v", err)
	}

	status = http.StatusInternalServerError
	if err := client.DeletePod(context.Background(), "default", "err"); err == nil {
		t.Fatal("DeletePod 500 should return error")
	}
}

func TestK8sStateLifecycleAndSorting(t *testing.T) {
	var st K8sState

	// Starting before any observe.
	m := st.Starting(6443)
	if m.State != "starting" || m.Port != 6443 {
		t.Fatalf("Starting = %+v", m)
	}

	snap := K8sSnapshot{
		Version: "v1.37.4",
		Port:    6443,
		Pods: []PodSample{
			{
				UID: "u-sys", Name: "coredns", Namespace: "kube-system",
				Status: "Running", Health: "ok", ReadyCount: 1, TotalCount: 1,
				System: true, CPUMilli: 25, CPUOK: true, MemBytes: 128 * 1024 * 1024, MemOK: true,
			},
			{
				UID: "u-b", Name: "z-pod", Namespace: "default",
				Status: "CrashLoopBackOff", Health: "err", ReadyCount: 0, TotalCount: 1,
				Restarts: 4, CPUMilli: 0, CPUOK: false, MemBytes: 0, MemOK: false,
			},
			{
				UID: "u-a", Name: "a-pod", Namespace: "default",
				Status: "Running", Health: "ok", ReadyCount: 1, TotalCount: 1,
				CPUMilli: 150, CPUOK: true, MemBytes: 64 * 1024 * 1024, MemOK: true,
			},
			{
				UID: "u-app", Name: "svc", Namespace: "app",
				Status: "Pending", Health: "warn", ReadyCount: 0, TotalCount: 1,
			},
		},
	}

	m = st.Observe(snap)
	if m.State != "running" || m.Version != "v1.37.4" || m.Port != 6443 {
		t.Fatalf("Observe header = %+v", m)
	}
	if m.ReadyPods != 2 || m.TotalPods != 4 {
		t.Errorf("pods counts = %d/%d, want 2/4", m.ReadyPods, m.TotalPods)
	}
	if m.CPU != "175m" {
		t.Errorf("total CPU = %q, want 175m", m.CPU)
	}
	if m.Mem != "192 MB" {
		t.Errorf("total Mem = %q, want 192 MB", m.Mem)
	}

	// Verify sorting: non-system first (app/svc, default/a-pod, default/z-pod), then kube-system/coredns.
	wantOrder := []string{"app/svc", "default/a-pod", "default/z-pod", "kube-system/coredns"}
	if len(m.Pods) != len(wantOrder) {
		t.Fatalf("len(Pods) = %d, want %d", len(m.Pods), len(wantOrder))
	}
	for i, want := range wantOrder {
		got := m.Pods[i].Namespace + "/" + m.Pods[i].Name
		if got != want {
			t.Errorf("Pods[%d] = %q, want %q", i, got, want)
		}
	}
	if m.Pods[1].Ready != "1/1" || m.Pods[1].CPU != "150m" || m.Pods[1].Mem != "64 MB" {
		t.Errorf("default/a-pod row = %+v", m.Pods[1])
	}
	if m.Pods[2].CPU != "—" || m.Pods[2].Mem != "—" || m.Pods[2].Health != "err" {
		t.Errorf("default/z-pod row = %+v", m.Pods[2])
	}

	// ResetBaseline inserts a nil gap into histories.
	st.ResetBaseline()
	m2 := st.Observe(snap)
	// Last 3 slots of totalCPU: [175, nil, 175].
	n := len(m2.CPUH)
	if m2.CPUH[n-3] != float64(175) || m2.CPUH[n-2] != nil || m2.CPUH[n-1] != float64(175) {
		t.Errorf("CPUH tail after ResetBaseline = [%v, %v, %v], want [175, nil, 175]",
			m2.CPUH[n-3], m2.CPUH[n-2], m2.CPUH[n-1])
	}

	// Starting preserves history.
	ms := st.Starting(6443)
	if ms.State != "starting" {
		t.Errorf("Starting state = %q", ms.State)
	}
	if st.totalCPU.count == 0 {
		t.Errorf("Starting should preserve history")
	}

	// Stop drops history.
	mstop := st.Stop(6443)
	if mstop.State != "stopped" || mstop.Port != 6443 {
		t.Errorf("Stop = %+v", mstop)
	}
	if st.totalCPU.count != 0 || len(st.byKey) != 0 {
		t.Errorf("Stop should clear state, got count=%d byKey=%d", st.totalCPU.count, len(st.byKey))
	}
}

func TestK8sStateCompletedPodsExcludedFromTotals(t *testing.T) {
	var st K8sState
	snap := K8sSnapshot{
		Version: "v1.37.4",
		Port:    6443,
		Pods: []PodSample{
			{UID: "u-1", Name: "coredns", Namespace: "kube-system", Status: "Running", Health: "ok", ReadyCount: 1, TotalCount: 1, System: true},
			{UID: "u-2", Name: "helm-install-traefik", Namespace: "kube-system", Status: "Succeeded", Health: "done", ReadyCount: 0, TotalCount: 1, System: true},
			{UID: "u-3", Name: "migrate-job", Namespace: "default", Status: "Succeeded", Health: "done", ReadyCount: 0, TotalCount: 1},
		},
	}
	m := st.Observe(snap)
	if m.ReadyPods != 1 || m.TotalPods != 1 {
		t.Errorf("ReadyPods/TotalPods = %d/%d, want 1/1 (Succeeded pods excluded)", m.ReadyPods, m.TotalPods)
	}
	if len(m.Pods) != 3 {
		t.Errorf("len(Pods) = %d, want 3 (Succeeded pods still listed)", len(m.Pods))
	}
}
