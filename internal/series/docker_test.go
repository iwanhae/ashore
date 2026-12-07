package series

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestPublicPorts(t *testing.T) {
	tests := []struct {
		name string
		raw  []portMap
		want []uint16
	}{
		{
			name: "nil",
			raw:  nil,
			want: nil,
		},
		{
			name: "empty",
			raw:  []portMap{},
			want: nil,
		},
		{
			name: "zero and out of range only",
			raw: []portMap{
				{Private: 5432, Public: 0, Type: "tcp"},
				{Private: 80, Public: -1, Type: "tcp"},
				{Private: 80, Public: 65536, Type: "tcp"},
				{Private: 80, Public: 70000, Type: "tcp"},
			},
			want: nil,
		},
		{
			name: "dual stack duplicates",
			raw: []portMap{
				{Private: 80, Public: 8080, Type: "tcp"},
				{Private: 80, Public: 8080, Type: "tcp"},
			},
			want: []uint16{8080},
		},
		{
			name: "unsorted with duplicates and boundaries",
			raw: []portMap{
				{Private: 8080, Public: 9001, Type: "tcp"},
				{Private: 443, Public: 443, Type: "tcp"},
				{Private: 80, Public: 8080, Type: "tcp"},
				{Private: 8080, Public: 9001, Type: "tcp"},
				{Private: 5432, Public: 0, Type: "tcp"},
				{Private: 1, Public: -5, Type: "tcp"},
				{Private: 2, Public: 65536, Type: "tcp"},
				{Private: 65535, Public: 65535, Type: "udp"},
				{Private: 1, Public: 1, Type: "tcp"},
				{Private: 443, Public: 443, Type: "udp"},
			},
			want: []uint16{1, 443, 8080, 9001, 65535},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := publicPorts(tc.raw)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("publicPorts() = %v, want %v", got, tc.want)
			}
		})
	}

	// Verify realistic Docker /containers/json dual-stack payload decoding.
	var items []listed
	rawJSON := `[{
		"Id":"abc","Names":["/web"],"State":"running",
		"Ports":[
			{"IP":"0.0.0.0","PrivatePort":8080,"PublicPort":9001,"Type":"tcp"},
			{"IP":"::","PrivatePort":8080,"PublicPort":9001,"Type":"tcp"},
			{"PrivatePort":5432,"Type":"tcp"},
			{"IP":"::","PrivatePort":80,"PublicPort":8080,"Type":"tcp"},
			{"IP":"0.0.0.0","PrivatePort":80,"PublicPort":8080,"Type":"tcp"}
		]
	}]`
	if err := json.Unmarshal([]byte(rawJSON), &items); err != nil {
		t.Fatal(err)
	}
	got := publicPorts(items[0].Ports)
	want := []uint16{8080, 9001}
	if !slices.Equal(got, want) {
		t.Fatalf("decoded publicPorts() = %v, want %v", got, want)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func jsonResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Status:     fmt.Sprintf("%d %s", status, http.StatusText(status)),
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func assertListQuery(t *testing.T, r *http.Request) {
	t.Helper()
	if r.URL.Query().Has("all") || r.URL.RawQuery != "" {
		t.Errorf("list request query = %q, want empty (no all parameter)", r.URL.RawQuery)
	}
}

func assertStatsQuery(t *testing.T, r *http.Request) {
	t.Helper()
	q := r.URL.Query()
	if q.Get("stream") != "0" || q.Get("one-shot") != "1" {
		t.Errorf("stats request %s query = %q, want stream=0 and one-shot=1", r.URL.Path, r.URL.RawQuery)
	}
}

func TestPollQueryParameters(t *testing.T) {
	var listCalls, statsCalls atomic.Int32
	c := &Client{
		http: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				switch r.URL.Path {
				case "/containers/json":
					listCalls.Add(1)
					assertListQuery(t, r)
					return jsonResponse(http.StatusOK, `[
						{"Id":"abc","Names":["/web"],"State":"running"},
						{"Id":"old","Names":["/old"],"State":"exited"}
					]`), nil
				case "/containers/abc/stats":
					statsCalls.Add(1)
					assertStatsQuery(t, r)
					return jsonResponse(http.StatusOK, `{
						"cpu_stats":{"cpu_usage":{"total_usage":10},"system_cpu_usage":50,"online_cpus":2},
						"memory_stats":{"usage":4096,"stats":{"inactive_file":1024}},
						"networks":{"eth0":{"rx_bytes":12,"tx_bytes":34}}
					}`), nil
				default:
					t.Errorf("unexpected request: %s?%s", r.URL.Path, r.URL.RawQuery)
					return jsonResponse(http.StatusNotFound, "not found"), nil
				}
			}),
		},
	}

	got, err := c.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if listCalls.Load() != 1 || statsCalls.Load() != 1 {
		t.Fatalf("calls: list=%d stats=%d, want 1 and 1", listCalls.Load(), statsCalls.Load())
	}
	if len(got) != 1 || got[0].Missing || got[0].ID != "abc" || got[0].Name != "web" || got[0].Mem != 3072 {
		t.Fatalf("got = %+v, want single running sample for abc", got)
	}
}

func TestPollPreservesPortsWhenStatsFailOrCanceled(t *testing.T) {
	t.Run("stats error", func(t *testing.T) {
		c := &Client{
			http: &http.Client{
				Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					switch r.URL.Path {
					case "/containers/json":
						assertListQuery(t, r)
						return jsonResponse(http.StatusOK, `[{
							"Id":"abc","Names":["/web"],"State":"running",
							"Ports":[
								{"IP":"0.0.0.0","PrivatePort":8080,"PublicPort":9001,"Type":"tcp"},
								{"IP":"::","PrivatePort":8080,"PublicPort":9001,"Type":"tcp"},
								{"IP":"0.0.0.0","PrivatePort":80,"PublicPort":8080,"Type":"tcp"}
							]
						}]`), nil
					case "/containers/abc/stats":
						assertStatsQuery(t, r)
						return jsonResponse(http.StatusInternalServerError, "boom"), nil
					default:
						return jsonResponse(http.StatusNotFound, "not found"), nil
					}
				}),
			},
		}
		got, err := c.Poll(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		wantPorts := []uint16{8080, 9001}
		if len(got) != 1 || !got[0].Missing || !slices.Equal(got[0].Ports, wantPorts) {
			t.Fatalf("got = %+v, want Missing=true Ports=%v", got, wantPorts)
		}
	})

	t.Run("ctx canceled while waiting for semaphore", func(t *testing.T) {
		const n = maxParallel + 4
		items := make([]string, n)
		for i := range n {
			items[i] = fmt.Sprintf(
				`{"Id":"c%d","Names":["/app%d"],"State":"running","Ports":[{"IP":"0.0.0.0","PrivatePort":8080,"PublicPort":9001,"Type":"tcp"},{"IP":"::","PrivatePort":8080,"PublicPort":9001,"Type":"tcp"},{"IP":"0.0.0.0","PrivatePort":80,"PublicPort":8080,"Type":"tcp"}]}`,
				i, i,
			)
		}
		listJSON := "[" + strings.Join(items, ",") + "]"

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var inFlight atomic.Int32
		c := &Client{
			http: &http.Client{
				Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					if r.URL.Path == "/containers/json" {
						assertListQuery(t, r)
						return jsonResponse(http.StatusOK, listJSON), nil
					}
					assertStatsQuery(t, r)
					if inFlight.Add(1) == maxParallel {
						cancel()
					}
					<-r.Context().Done()
					return nil, r.Context().Err()
				}),
			},
		}

		got, err := c.Poll(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != n {
			t.Fatalf("samples = %d, want %d", len(got), n)
		}
		wantPorts := []uint16{8080, 9001}
		for i, sm := range got {
			if !sm.Missing || !slices.Equal(sm.Ports, wantPorts) {
				t.Fatalf("sample[%d] = %+v, want Missing=true Ports=%v", i, sm, wantPorts)
			}
		}
	})
}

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
			assertListQuery(t, r)
			_, _ = w.Write([]byte(`[
				{"Id":"abc","Names":["/web"],"State":"running",
				 "Ports":[
				   {"IP":"0.0.0.0","PrivatePort":8080,"PublicPort":9001,"Type":"tcp"},
				   {"IP":"::","PrivatePort":8080,"PublicPort":9001,"Type":"tcp"},
				   {"PrivatePort":5432,"Type":"tcp"},
				   {"IP":"::","PrivatePort":80,"PublicPort":8080,"Type":"tcp"},
				   {"IP":"0.0.0.0","PrivatePort":80,"PublicPort":8080,"Type":"tcp"}
				 ]},
				{"Id":"old","Names":["/old"],"State":"exited"}
			]`))
		case r.URL.Path == "/containers/abc/stats":
			assertStatsQuery(t, r)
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
	wantPorts := []uint16{8080, 9001}
	if !slices.Equal(sm.Ports, wantPorts) {
		t.Fatalf("ports = %v, want %v", sm.Ports, wantPorts)
	}
	var st State
	model := st.Observe(time.Unix(0, 0), got)
	if model.Rows[0].Mem != "3.9 KB" && model.Rows[0].Mem != "4000 B" {
		t.Fatalf("mem label = %s", model.Rows[0].Mem)
	}
}

// Poll fetches container stats in parallel to stay inside the menu poll budget
// even when many containers are running or daemon responses are slow.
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
			assertListQuery(t, r)
			_, _ = w.Write([]byte("[" + strings.Join(listed, ",") + "]"))
		case strings.HasSuffix(r.URL.Path, "/stats"):
			assertStatsQuery(t, r)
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

func TestStopAndRestartContainer(t *testing.T) {
	tests := []struct {
		name       string
		action     string
		id         string
		status     int
		body       string
		wantPath   string
		wantErr    bool
		wantSubstr string
	}{
		{
			name:     "stop 204 no content",
			action:   "stop",
			id:       "abc123def456",
			status:   http.StatusNoContent,
			wantPath: "/containers/abc123def456/stop",
		},
		{
			name:     "stop 304 not modified",
			action:   "stop",
			id:       "abc123def456",
			status:   http.StatusNotModified,
			wantPath: "/containers/abc123def456/stop",
		},
		{
			name:       "stop 404 error",
			action:     "stop",
			id:         "missing",
			status:     http.StatusNotFound,
			body:       `{"message":"No such container: missing"}`,
			wantPath:   "/containers/missing/stop",
			wantErr:    true,
			wantSubstr: "No such container",
		},
		{
			name:       "stop 500 empty body",
			action:     "stop",
			id:         "boom",
			status:     http.StatusInternalServerError,
			wantPath:   "/containers/boom/stop",
			wantErr:    true,
			wantSubstr: "500 Internal Server Error",
		},
		{
			name:     "restart 204 no content",
			action:   "restart",
			id:       "abc123def456",
			status:   http.StatusNoContent,
			wantPath: "/containers/abc123def456/restart",
		},
		{
			name:     "restart 304 not modified",
			action:   "restart",
			id:       "abc123def456",
			status:   http.StatusNotModified,
			wantPath: "/containers/abc123def456/restart",
		},
		{
			name:       "restart 404 error",
			action:     "restart",
			id:         "missing",
			status:     http.StatusNotFound,
			body:       `{"message":"No such container"}`,
			wantPath:   "/containers/missing/restart",
			wantErr:    true,
			wantSubstr: "404 Not Found",
		},
		{
			name:     "escapes container id path segment",
			action:   "stop",
			id:       "a/b?x=1",
			status:   http.StatusNoContent,
			wantPath: "/containers/a%2Fb%3Fx=1/stop",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var called atomic.Int32
			c := &Client{
				http: &http.Client{
					Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
						called.Add(1)
						if r.Method != http.MethodPost {
							t.Errorf("method = %s, want POST", r.Method)
						}
						if r.URL.EscapedPath() != tc.wantPath {
							t.Errorf("path = %q, want %q", r.URL.EscapedPath(), tc.wantPath)
						}
						if r.URL.RawQuery != "" {
							t.Errorf("raw query = %q, want empty", r.URL.RawQuery)
						}
						return jsonResponse(tc.status, tc.body), nil
					}),
				},
			}
			var err error
			if tc.action == "stop" {
				err = c.StopContainer(context.Background(), tc.id)
			} else {
				err = c.RestartContainer(context.Background(), tc.id)
			}
			if called.Load() != 1 {
				t.Fatalf("HTTP calls = %d, want 1", called.Load())
			}
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				if tc.wantSubstr != "" && !strings.Contains(err.Error(), tc.wantSubstr) {
					t.Fatalf("error = %q, want substring %q", err.Error(), tc.wantSubstr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}

	t.Run("empty container id fails before HTTP", func(t *testing.T) {
		var called atomic.Int32
		c := &Client{
			http: &http.Client{
				Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					called.Add(1)
					return jsonResponse(http.StatusNoContent, ""), nil
				}),
			},
		}
		if err := c.StopContainer(context.Background(), ""); err == nil {
			t.Fatal("StopContainer(\"\") = nil, want error")
		}
		if err := c.RestartContainer(context.Background(), ""); err == nil {
			t.Fatal("RestartContainer(\"\") = nil, want error")
		}
		if called.Load() != 0 {
			t.Fatalf("HTTP calls = %d, want 0", called.Load())
		}
	})
}
