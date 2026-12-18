package k8s

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
)

func TestServiceProxyL4SyncAndDNS(t *testing.T) {
	var patchMu sync.Mutex
	patched := map[string]string{}

	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPatch {
			body, _ := io.ReadAll(r.Body)
			patchMu.Lock()
			patched[r.URL.Path] = string(body)
			patchMu.Unlock()
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
			return
		}
		switch r.URL.Path {
		case "/api/v1/services":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{
					{
						"metadata": map[string]any{"name": "pg", "namespace": "dev"},
						"spec": map[string]any{
							"type":      "ClusterIP",
							"clusterIP": "10.43.0.10",
							"ports":     []map[string]any{{"name": "pg", "protocol": "TCP", "port": 5432}},
						},
					},
					{
						"metadata": map[string]any{"name": "pg", "namespace": "prod"},
						"spec": map[string]any{
							"type":      "ClusterIP",
							"clusterIP": "10.43.0.11",
							"ports":     []map[string]any{{"name": "pg", "protocol": "TCP", "port": 5432}},
						},
					},
					{
						"metadata": map[string]any{"name": "gw", "namespace": "gateway"},
						"spec": map[string]any{
							"type":      "LoadBalancer",
							"clusterIP": "10.43.0.12",
							"ports":     []map[string]any{{"name": "http", "protocol": "TCP", "port": 80}},
						},
					},
				},
			})
		case "/api/v1/endpoints":
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer apiSrv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	p := newServiceProxy(apiSrv.URL, apiSrv.Client(), func(context.Context, string, uint16) (net.Conn, error) {
		return nil, io.EOF
	})
	p.dnsAddr = "" // do not bind real UDP port in unit test
	p.logf = nil   // silence expected 127.20.0.x bind errors on machines without lo0 aliases
	defer p.closeAllListeners()

	// Disabled by default -> no IPs allocated, no LB patches.
	p.checkL4Net = func() bool { return false }
	if err := p.SyncOnce(ctx); err != nil {
		t.Fatalf("SyncOnce(disabled): %v", err)
	}
	if _, ok := p.lookupLocalDNS("pg.dev.ashore.local"); ok {
		t.Fatal("expected DNS lookup to fail when L4 net is disabled")
	}

	// Enabled -> distinct 127.20.0.x IPs allocated, LB patched with its dedicated IP.
	p.checkL4Net = func() bool { return true }
	if err := p.SyncOnce(ctx); err != nil {
		t.Fatalf("SyncOnce(enabled): %v", err)
	}

	ipDev, ok1 := p.lookupLocalDNS("pg.dev.ashore.local")
	ipProd, ok2 := p.lookupLocalDNS("pg.prod.ashore.local")
	ipGW, ok3 := p.lookupLocalDNS("gw.gateway.ashore.local")
	ipWild, ok4 := p.lookupLocalDNS("myapp.ashore.local")
	if !ok1 || !ok2 || !ok3 || !ok4 {
		t.Fatalf("DNS lookups failed: dev=%v prod=%v gw=%v wild=%v", ok1, ok2, ok3, ok4)
	}
	if ipDev == ipProd || ipDev == ipGW || ipProd == ipGW {
		t.Fatalf("expected distinct IPs, got dev=%s prod=%s gw=%s", ipDev, ipProd, ipGW)
	}
	if ipWild != ipGW {
		t.Fatalf("wildcard myapp.ashore.local = %s, want LoadBalancer IP %s", ipWild, ipGW)
	}

	patchMu.Lock()
	body := patched["/api/v1/namespaces/gateway/services/gw/status"]
	patchMu.Unlock()
	if !strings.Contains(body, ipGW.String()) {
		t.Fatalf("LB status patch = %q, want IP %s", body, ipGW)
	}

	// Verify port 80 mapped to LocalHTTPPort (10080) and 5432 kept as 5432.
	p.mu.RLock()
	_, hasDev5432 := p.l4Routes[l4Key{IP: ipDev.String(), Port: 5432}]
	_, hasProd5432 := p.l4Routes[l4Key{IP: ipProd.String(), Port: 5432}]
	_, hasGW10080 := p.l4Routes[l4Key{IP: ipGW.String(), Port: LocalHTTPPort}]
	p.mu.RUnlock()
	if !hasDev5432 || !hasProd5432 || !hasGW10080 {
		t.Fatalf("missing expected L4 routes: dev5432=%v prod5432=%v gw10080=%v", hasDev5432, hasProd5432, hasGW10080)
	}
}

func TestServiceProxyL4RawTCPForward(t *testing.T) {
	// Start a local echo server simulating a guest Pod.
	backendLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer backendLn.Close()
	go func() {
		for {
			c, err := backendLn.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				buf := make([]byte, 64)
				n, _ := conn.Read(buf)
				_, _ = conn.Write([]byte("l4:" + string(buf[:n])))
			}(c)
		}
	}()

	p := newServiceProxy("http://unused", http.DefaultClient, func(ctx context.Context, ip string, port uint16) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", backendLn.Addr().String())
	})
	defer p.closeAllListeners()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	listenPort := ln.Addr().(*net.TCPAddr).Port
	key := l4Key{IP: "127.0.0.1", Port: listenPort}
	p.l4Routes[key] = &serviceRoute{
		Namespace:   "dev",
		Name:        "pg",
		ServicePort: 5432,
		Backends:    []backendAddr{{IP: "10.42.0.9", Port: 5432}},
	}
	p.l4ByKey["dev/pg"] = netip.MustParseAddr("127.20.0.9")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go p.serveL4(ctx, key, ln)

	tc, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer tc.Close()
	_, _ = tc.Write([]byte("hello"))
	buf := make([]byte, 32)
	n, err := tc.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	if string(buf[:n]) != "l4:hello" {
		t.Fatalf("got %q, want %q", string(buf[:n]), "l4:hello")
	}
}
