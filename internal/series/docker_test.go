package series

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMemoryUsageDropsInactiveFile(t *testing.T) {
	got := memoryUsage(5000, map[string]float64{"inactive_file": 1000})
	if got != 4000 {
		t.Fatalf("usage = %v", got)
	}
	if got := memoryUsage(5000, map[string]float64{"inactive_file": 9000}); got != 5000 {
		t.Fatalf("oversize cache = %v", got)
	}
}

func TestPollReadsRunningContainers(t *testing.T) {
	sock := filepath.Join("/tmp", fmt.Sprintf("ashore-stats-%d.sock", os.Getpid()))
	_ = os.Remove(sock)
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = ln.Close()
		_ = os.Remove(sock)
	})
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/containers/json":
			_, _ = w.Write([]byte(`[
				{"Id":"abc","Names":["/web"],"State":"running",
				 "Ports":[{"PrivatePort":8080,"PublicPort":9001,"Type":"tcp"},{"PrivatePort":5432,"Type":"tcp"}]},
				{"Id":"old","Names":["/old"],"State":"exited"}
			]`))
		case r.URL.Path == "/containers/abc/stats":
			_, _ = w.Write([]byte(`{
				"cpu_stats":{"cpu_usage":{"total_usage":10},"system_cpu_usage":50,"online_cpus":4},
				"memory_stats":{"usage":5000,"stats":{"inactive_file":1000}},
				"networks":{"eth0":{"rx_bytes":8,"tx_bytes":3},"eth1":{"rx_bytes":2,"tx_bytes":1}}
			}`))
		default:
			http.NotFound(w, r)
		}
	})}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })

	got, err := NewClient(sock).Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("samples = %+v", got)
	}
	sm := got[0]
	if sm.Name != "web" || sm.Mem != 4000 || sm.Online != 4 || sm.Rx != 10 || sm.Tx != 4 {
		t.Fatalf("sample = %+v", sm)
	}
	if len(sm.Ports) != 1 || sm.Ports[0] != 9001 {
		t.Fatalf("ports = %v, want [9001]", sm.Ports)
	}
	var st State
	model := st.Observe(time.Unix(0, 0), got)
	if model.Rows[0].Mem != "3.9 KB" && model.Rows[0].Mem != "4000 B" {
		t.Fatalf("mem label = %s", model.Rows[0].Mem)
	}
}

// The daemon needs about two seconds for one stats sample, so Poll must
// fetch containers in parallel to stay inside the menu poll budget.
func TestPollFetchesStatsInParallel(t *testing.T) {
	sock := filepath.Join("/tmp", fmt.Sprintf("ashore-parallel-%d.sock", os.Getpid()))
	_ = os.Remove(sock)
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = ln.Close()
		_ = os.Remove(sock)
	})

	const n = 4
	ids := make([]string, n)
	listed := make([]string, n)
	for i := range ids {
		ids[i] = fmt.Sprintf("c%d", i)
		listed[i] = fmt.Sprintf(`{"Id":%q,"Names":["/app%d"],"State":"running"}`, ids[i], i)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/containers/json":
			_, _ = w.Write([]byte("[" + strings.Join(listed, ",") + "]"))
		case strings.HasSuffix(r.URL.Path, "/stats"):
			time.Sleep(500 * time.Millisecond)
			_, _ = w.Write([]byte(`{"cpu_stats":{"cpu_usage":{"total_usage":10},"system_cpu_usage":50,"online_cpus":1},"memory_stats":{"usage":100}}`))
		default:
			http.NotFound(w, r)
		}
	})}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })

	// Four sequential 500 ms requests need two seconds and miss this budget;
	// four parallel requests finish in about half a second.
	ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
	defer cancel()
	got, err := NewClient(sock).Poll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != n {
		t.Fatalf("samples = %d, want %d", len(got), n)
	}
	for _, sm := range got {
		if sm.Missing {
			t.Fatalf("missing sample: %+v", sm)
		}
	}
}
