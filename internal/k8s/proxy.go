package k8s

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"z.gfire.dev/gvx/pkg/tcpip"
	"z.gfire.dev/gvx/pkg/tcpip/adapters/gonet"
	"z.gfire.dev/gvx/pkg/tcpip/network/ipv4"
	"z.gfire.dev/gvx/pkg/tcpip/stack"
)

const (
	proxySyncInterval = 2 * time.Second
	proxyDialTimeout  = 5 * time.Second
)

type dialGuestFunc func(ctx context.Context, ip string, port uint16) (net.Conn, error)

func stackDialer(st *stack.Stack) dialGuestFunc {
	return func(ctx context.Context, ip string, port uint16) (net.Conn, error) {
		addr, err := netip.ParseAddr(ip)
		if err != nil || !addr.Is4() {
			return nil, fmt.Errorf("invalid IPv4 backend %q", ip)
		}
		fa := tcpip.FullAddress{
			Addr: tcpip.AddrFrom4(addr.As4()),
			Port: port,
		}
		return gonet.DialContextTCP(ctx, st, fa, ipv4.ProtocolNumber)
	}
}

type backendAddr struct {
	IP   string
	Port uint16
}

type serviceRoute struct {
	Namespace   string
	Name        string
	ServicePort uint16
	ClusterIP   string
	Backends    []backendAddr
}

type l4Key struct {
	IP   string
	Port int
}

type portListener struct {
	ln     net.Listener
	cancel context.CancelFunc
}

// serviceProxy watches Kubernetes Services and Endpoints and, when
// *.ashore.local L4 networking is enabled (`ashore k8s net enable`), assigns
// each Service a dedicated loopback IP (127.20.0.1-254), binds pure L4 TCP
// listeners, answers *.ashore.local DNS queries, and assigns LoadBalancer IPs.
type serviceProxy struct {
	apiBaseURL string
	httpClient *http.Client
	dialGuest  dialGuestFunc
	checkL4Net func() bool
	dnsAddr    string
	logf       func(format string, args ...any)

	mu          sync.RWMutex
	l4Alloc     *ipAllocator
	l4ByKey     map[string]netip.Addr
	l4DefaultLB netip.Addr
	l4Routes    map[l4Key]*serviceRoute
	l4Listeners map[l4Key]*portListener
	l4BindErrs  map[l4Key]string
	dnsCancel   context.CancelFunc
	rr          atomic.Uint64
}

func newServiceProxy(apiBaseURL string, hc *http.Client, dial dialGuestFunc) *serviceProxy {
	return &serviceProxy{
		apiBaseURL: strings.TrimRight(apiBaseURL, "/"),
		httpClient: hc,
		dialGuest:  dial,
		checkL4Net: func() bool { return InspectNet().Enabled },
		dnsAddr:    fmt.Sprintf("127.0.0.1:%d", LocalDNSPort),
		logf: func(format string, args ...any) {
			fmt.Fprintf(os.Stderr, format, args...)
		},
		l4Alloc:     newIPAllocator(),
		l4ByKey:     map[string]netip.Addr{},
		l4Routes:    map[l4Key]*serviceRoute{},
		l4Listeners: map[l4Key]*portListener{},
		l4BindErrs:  map[l4Key]string{},
	}
}

// runServiceProxy waits until k3s is ready, then runs the L4 proxy sync loop
// until ctx is canceled.
func runServiceProxy(ctx context.Context, st *stack.Stack, kubeconfigPath string, apiPort int) {
	if st == nil {
		return
	}
	var hc *http.Client
	for {
		if ctx.Err() != nil {
			return
		}
		if Ready(kubeconfigPath, apiPort) {
			var err error
			hc, err = NewHTTPClient(kubeconfigPath, 5*time.Second)
			if err == nil {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(1 * time.Second):
		}
	}
	defer hc.CloseIdleConnections()

	baseURL := fmt.Sprintf("https://127.0.0.1:%d", apiPort)
	p := newServiceProxy(baseURL, hc, stackDialer(st))
	p.Run(ctx)
}

// Run continuously syncs Kubernetes Services and manages L4 listeners until
// ctx is canceled.
func (p *serviceProxy) Run(ctx context.Context) {
	defer p.closeAllListeners()
	_ = p.SyncOnce(ctx)
	tick := time.NewTicker(proxySyncInterval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			_ = p.SyncOnce(ctx)
		}
	}
}

func (p *serviceProxy) closeAllListeners() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for k, pl := range p.l4Listeners {
		pl.cancel()
		_ = pl.ln.Close()
		delete(p.l4Listeners, k)
	}
	if p.dnsCancel != nil {
		p.dnsCancel()
		p.dnsCancel = nil
	}
}

type k8sServiceList struct {
	Items []k8sService `json:"items"`
}

type k8sService struct {
	Metadata struct {
		Name      string `json:"name"`
		Namespace string `json:"namespace"`
	} `json:"metadata"`
	Spec struct {
		Type      string `json:"type"`
		ClusterIP string `json:"clusterIP"`
		Ports     []struct {
			Name     string `json:"name"`
			Protocol string `json:"protocol"`
			Port     int    `json:"port"`
		} `json:"ports"`
	} `json:"spec"`
	Status struct {
		LoadBalancer struct {
			Ingress []struct {
				IP string `json:"ip"`
			} `json:"ingress"`
		} `json:"loadBalancer"`
	} `json:"status"`
}

type k8sEndpointsList struct {
	Items []k8sEndpoints `json:"items"`
}

type k8sEndpoints struct {
	Metadata struct {
		Name      string `json:"name"`
		Namespace string `json:"namespace"`
	} `json:"metadata"`
	Subsets []struct {
		Addresses []struct {
			IP string `json:"ip"`
		} `json:"addresses"`
		Ports []struct {
			Name     string `json:"name"`
			Port     int    `json:"port"`
			Protocol string `json:"protocol"`
		} `json:"ports"`
	} `json:"subsets"`
}

// SyncOnce fetches Services and Endpoints from the K8s API and reconciles L4
// listeners, DNS records, and LoadBalancer statuses when L4 networking is enabled.
func (p *serviceProxy) SyncOnce(ctx context.Context) error {
	if p.checkL4Net == nil || !p.checkL4Net() {
		p.mu.Lock()
		p.reconcileL4Locked(ctx, false, nil, netip.Addr{}, nil)
		p.mu.Unlock()
		return nil
	}

	var svcs k8sServiceList
	if err := p.getJSON(ctx, "/api/v1/services", &svcs); err != nil {
		return err
	}
	var eps k8sEndpointsList
	_ = p.getJSON(ctx, "/api/v1/endpoints", &eps)

	epByKey := make(map[string]k8sEndpoints, len(eps.Items))
	for _, ep := range eps.Items {
		epByKey[ep.Metadata.Namespace+"/"+ep.Metadata.Name] = ep
	}

	activeKeys := make(map[string]bool, len(svcs.Items))
	for _, svc := range svcs.Items {
		ns, name := svc.Metadata.Namespace, svc.Metadata.Name
		if ns == "" || name == "" || (ns == "default" && name == "kubernetes") || strings.EqualFold(svc.Spec.Type, "ExternalName") {
			continue
		}
		activeKeys[ns+"/"+name] = true
	}
	l4IPs := p.l4Alloc.Reconcile(activeKeys)

	nextL4Routes := map[l4Key]*serviceRoute{}
	var lbKeys []string
	type lbPatch struct {
		ns, name, ip string
	}
	var needLBStatus []lbPatch

	for _, svc := range svcs.Items {
		ns := svc.Metadata.Namespace
		name := svc.Metadata.Name
		if ns == "" || name == "" {
			continue
		}
		if ns == "default" && name == "kubernetes" {
			continue
		}
		if strings.EqualFold(svc.Spec.Type, "ExternalName") {
			continue
		}

		key := ns + "/" + name
		addr, hasIP := l4IPs[key]
		if !hasIP {
			continue
		}

		if strings.EqualFold(svc.Spec.Type, "LoadBalancer") {
			lbKeys = append(lbKeys, key)
			if !hasLoadBalancerIP(svc, addr.String()) {
				needLBStatus = append(needLBStatus, lbPatch{ns: ns, name: name, ip: addr.String()})
			}
		}

		ep := epByKey[key]
		clusterIP := svc.Spec.ClusterIP
		if clusterIP == "None" {
			clusterIP = ""
		}

		for _, sp := range svc.Spec.Ports {
			proto := strings.ToUpper(sp.Protocol)
			if proto != "" && proto != "TCP" {
				continue
			}
			l4Port := mapL4ListenPort(sp.Port)
			if l4Port <= 0 {
				continue
			}
			backends := resolveEndpointBackends(ep, sp.Name, len(svc.Spec.Ports) == 1)
			nextL4Routes[l4Key{IP: addr.String(), Port: l4Port}] = &serviceRoute{
				Namespace:   ns,
				Name:        name,
				ServicePort: uint16(sp.Port),
				ClusterIP:   clusterIP,
				Backends:    backends,
			}
		}
	}

	sort.Strings(lbKeys)
	var defaultLB netip.Addr
	for _, k := range lbKeys {
		if !strings.HasPrefix(k, "kube-system/") {
			defaultLB = l4IPs[k]
			break
		}
	}
	if !defaultLB.IsValid() && len(lbKeys) > 0 {
		defaultLB = l4IPs[lbKeys[0]]
	}

	p.mu.Lock()
	p.reconcileL4Locked(ctx, true, l4IPs, defaultLB, nextL4Routes)
	p.mu.Unlock()

	for _, patch := range needLBStatus {
		_ = p.patchLoadBalancerStatus(ctx, patch.ns, patch.name, patch.ip)
	}
	return nil
}

func hasLoadBalancerIP(svc k8sService, ip string) bool {
	for _, ing := range svc.Status.LoadBalancer.Ingress {
		if ing.IP == ip {
			return true
		}
	}
	return false
}

func resolveEndpointBackends(ep k8sEndpoints, portName string, singleServicePort bool) []backendAddr {
	var out []backendAddr
	for _, sub := range ep.Subsets {
		var matchedPort uint16
		for _, p := range sub.Ports {
			proto := strings.ToUpper(p.Protocol)
			if proto != "" && proto != "TCP" {
				continue
			}
			if p.Port <= 0 || p.Port > 65535 {
				continue
			}
			if (portName != "" && p.Name == portName) || (portName == "" && (singleServicePort || len(sub.Ports) == 1)) {
				matchedPort = uint16(p.Port)
				break
			}
		}
		if matchedPort == 0 {
			continue
		}
		for _, addr := range sub.Addresses {
			if addr.IP != "" {
				out = append(out, backendAddr{IP: addr.IP, Port: matchedPort})
			}
		}
	}
	return out
}

func mapL4ListenPort(servicePort int) int {
	if servicePort <= 0 || servicePort > 65535 {
		return 0
	}
	switch servicePort {
	case 80:
		return LocalHTTPPort
	case 443:
		return LocalHTTPSPort
	default:
		if servicePort < 1024 {
			return 0
		}
		return servicePort
	}
}

func (p *serviceProxy) lookupLocalDNS(qname string) (netip.Addr, bool) {
	svc, ns, allowLB, ok := parseAshoreLocalDomain(qname)
	if !ok {
		return netip.Addr{}, false
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if svc != "" && ns != "" {
		if addr, found := p.l4ByKey[ns+"/"+svc]; found {
			return addr, true
		}
	}
	if allowLB && p.l4DefaultLB.IsValid() {
		return p.l4DefaultLB, true
	}
	return netip.Addr{}, false
}

func (p *serviceProxy) reconcileL4Locked(ctx context.Context, enabled bool, ips map[string]netip.Addr, defaultLB netip.Addr, nextRoutes map[l4Key]*serviceRoute) {
	if !enabled {
		p.l4ByKey = map[string]netip.Addr{}
		p.l4DefaultLB = netip.Addr{}
		p.l4Routes = map[l4Key]*serviceRoute{}
		for k, pl := range p.l4Listeners {
			pl.cancel()
			_ = pl.ln.Close()
			delete(p.l4Listeners, k)
			delete(p.l4BindErrs, k)
		}
		if p.dnsCancel != nil {
			p.dnsCancel()
			p.dnsCancel = nil
		}
		return
	}

	p.l4ByKey = ips
	p.l4DefaultLB = defaultLB
	p.l4Routes = nextRoutes

	if p.dnsCancel == nil && p.dnsAddr != "" {
		dctx, cancel := context.WithCancel(ctx)
		p.dnsCancel = cancel
		srv := &localDNSServer{
			addr:   p.dnsAddr,
			lookup: p.lookupLocalDNS,
			logf:   p.logf,
		}
		go func() {
			if err := srv.Serve(dctx); err != nil && p.logf != nil {
				p.logf("ashore k8s dns (%s): %v\n", p.dnsAddr, err)
			}
		}()
	}

	for k, pl := range p.l4Listeners {
		if _, ok := nextRoutes[k]; !ok {
			pl.cancel()
			_ = pl.ln.Close()
			delete(p.l4Listeners, k)
			delete(p.l4BindErrs, k)
		}
	}
	for k := range nextRoutes {
		if _, ok := p.l4Listeners[k]; ok {
			continue
		}
		ln, err := net.Listen("tcp", fmt.Sprintf("%s:%d", k.IP, k.Port))
		if err != nil {
			msg := err.Error()
			if p.l4BindErrs[k] != msg {
				p.l4BindErrs[k] = msg
				if p.logf != nil {
					p.logf("ashore k8s l4 proxy: listen %s:%d: %v\n", k.IP, k.Port, err)
				}
			}
			continue
		}
		delete(p.l4BindErrs, k)
		lctx, cancel := context.WithCancel(ctx)
		p.l4Listeners[k] = &portListener{ln: ln, cancel: cancel}
		go p.serveL4(lctx, k, ln)
	}
}

func (p *serviceProxy) serveL4(ctx context.Context, key l4Key, ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		go p.handleL4Conn(ctx, key, conn)
	}
}

func (p *serviceProxy) handleL4Conn(ctx context.Context, key l4Key, clientConn net.Conn) {
	defer clientConn.Close()

	p.mu.RLock()
	route := p.l4Routes[key]
	p.mu.RUnlock()
	if route == nil {
		return
	}
	target, ok := p.pickBackend(route)
	if !ok {
		return
	}
	dialCtx, cancel := context.WithTimeout(ctx, proxyDialTimeout)
	backendConn, err := p.dialGuest(dialCtx, target.IP, target.Port)
	cancel()
	if err != nil {
		return
	}
	defer backendConn.Close()

	splice(clientConn, backendConn)
}

func (p *serviceProxy) pickBackend(r *serviceRoute) (backendAddr, bool) {
	if len(r.Backends) > 0 {
		idx := p.rr.Add(1) - 1
		return r.Backends[idx%uint64(len(r.Backends))], true
	}
	if r.ClusterIP != "" && r.ServicePort > 0 {
		return backendAddr{IP: r.ClusterIP, Port: r.ServicePort}, true
	}
	return backendAddr{}, false
}

func splice(client, backend net.Conn) {
	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(backend, client)
		if cw, ok := backend.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		}
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(client, backend)
		if cw, ok := client.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		}
		done <- struct{}{}
	}()
	<-done
	<-done
}

func (p *serviceProxy) getJSON(ctx context.Context, path string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.apiBaseURL+path, nil)
	if err != nil {
		return err
	}
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("k8s api %s: status %d", path, resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(dst)
}

func (p *serviceProxy) patchLoadBalancerStatus(ctx context.Context, ns, name, ip string) error {
	endpoint := fmt.Sprintf("%s/api/v1/namespaces/%s/services/%s/status",
		p.apiBaseURL, url.PathEscape(ns), url.PathEscape(name))
	body := fmt.Sprintf(`{"status":{"loadBalancer":{"ingress":[{"ip":%q}]}}}`, ip)
	req, err := http.NewRequestWithContext(ctx, http.MethodPatch, endpoint, strings.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/merge-patch+json")
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("patch status %s/%s: %d", ns, name, resp.StatusCode)
	}
	return nil
}
