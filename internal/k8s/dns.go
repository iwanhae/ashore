package k8s

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/fnv"
	"net"
	"net/netip"
	"strings"
	"sync"
)

const (
	// LocalDomain is the macOS local domain resolved by Ashore's built-in DNS
	// when L4 networking is enabled (`ashore k8s net enable`).
	LocalDomain = "ashore.local"
	// LocalDNSPort is the loopback UDP port where Ashore answers *.ashore.local queries.
	LocalDNSPort = 5354
	// LocalHTTPPort is the non-privileged loopback port targeted by pf for port 80.
	LocalHTTPPort = 10080
	// LocalHTTPSPort is the non-privileged loopback port targeted by pf for port 443.
	LocalHTTPSPort = 10443

	localSubnetA = 127
	localSubnetB = 20
	localSubnetC = 0
	localMinHost = 1
	localMaxHost = 254

	dnsTTLSeconds = 5
)

// parseAshoreLocalDomain parses a DNS query name under ".ashore.local".
//   - "<svc>.<ns>.ashore.local" -> (svc, ns, false, true)
//   - "<svc>.ashore.local"      -> (svc, "default", true, true)
//   - "<a.b...>.ashore.local"   -> ("", "", true, true) (wildcard -> LoadBalancer)
func parseAshoreLocalDomain(raw string) (svc, ns string, allowLB bool, ok bool) {
	name := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(raw)), ".")
	prefix, found := strings.CutSuffix(name, "."+LocalDomain)
	if !found || prefix == "" {
		return "", "", false, false
	}
	parts := strings.Split(prefix, ".")
	switch len(parts) {
	case 1:
		if parts[0] == "" {
			return "", "", false, false
		}
		return parts[0], "default", true, true
	case 2:
		if parts[0] == "" || parts[1] == "" {
			return "", "", false, false
		}
		return parts[0], parts[1], false, true
	default:
		return "", "", true, true
	}
}

// ipAllocator assigns stable loopback IPv4 addresses in 127.20.0.1-254 to
// Kubernetes Services ("ns/name").
type ipAllocator struct {
	mu      sync.Mutex
	byKey   map[string]netip.Addr
	byHost  map[byte]string
}

func newIPAllocator() *ipAllocator {
	return &ipAllocator{
		byKey:  map[string]netip.Addr{},
		byHost: map[byte]string{},
	}
}

// Reconcile assigns IPs to all activeKeys (keeping existing assignments sticky)
// and releases IPs for keys no longer present.
func (a *ipAllocator) Reconcile(activeKeys map[string]bool) map[string]netip.Addr {
	a.mu.Lock()
	defer a.mu.Unlock()

	for key, addr := range a.byKey {
		if !activeKeys[key] {
			delete(a.byKey, key)
			delete(a.byHost, addr.As4()[3])
		}
	}
	for key := range activeKeys {
		if _, ok := a.byKey[key]; ok {
			continue
		}
		if addr, ok := a.allocateLocked(key); ok {
			a.byKey[key] = addr
			a.byHost[addr.As4()[3]] = key
		}
	}
	out := make(map[string]netip.Addr, len(a.byKey))
	for k, v := range a.byKey {
		out[k] = v
	}
	return out
}

func (a *ipAllocator) allocateLocked(key string) (netip.Addr, bool) {
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	span := localMaxHost - localMinHost + 1
	start := int(h.Sum32() % uint32(span))
	for i := 0; i < span; i++ {
		host := byte(localMinHost + (start+i)%span)
		if _, used := a.byHost[host]; !used {
			return netip.AddrFrom4([4]byte{localSubnetA, localSubnetB, localSubnetC, host}), true
		}
	}
	return netip.Addr{}, false
}

// localDNSServer is a minimal stdlib-only RFC 1035 UDP DNS responder for
// *.ashore.local.
type localDNSServer struct {
	addr   string
	lookup func(qname string) (netip.Addr, bool)
	logf   func(format string, args ...any)
}

func (s *localDNSServer) Serve(ctx context.Context) error {
	pc, err := net.ListenPacket("udp", s.addr)
	if err != nil {
		return err
	}
	defer pc.Close()

	go func() {
		<-ctx.Done()
		_ = pc.Close()
	}()

	buf := make([]byte, 512)
	for {
		n, peer, err := pc.ReadFrom(buf)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return nil
			}
			continue
		}
		if resp := buildDNSResponse(buf[:n], s.lookup); len(resp) > 0 {
			_, _ = pc.WriteTo(resp, peer)
		}
	}
}

// buildDNSResponse parses a single-question DNS query and returns a wire-format
// DNS response. Returns nil for malformed packets.
func buildDNSResponse(req []byte, lookup func(qname string) (netip.Addr, bool)) []byte {
	if len(req) < 12 {
		return nil
	}
	flags := binary.BigEndian.Uint16(req[2:4])
	// Ignore responses (QR bit set).
	if flags&0x8000 != 0 {
		return nil
	}
	qdCount := binary.BigEndian.Uint16(req[4:6])
	if qdCount == 0 {
		return nil
	}
	qname, next, ok := decodeDNSName(req, 12)
	if !ok || next+4 > len(req) {
		return nil
	}
	qtype := binary.BigEndian.Uint16(req[next : next+2])
	qclass := binary.BigEndian.Uint16(req[next+2 : next+4])
	qEnd := next + 4

	const (
		typeA    = 1
		typeAAAA = 28
		typeANY  = 255
		classIN  = 1
	)

	ip, found := lookup(qname)
	// Response flags: QR=1, AA=1, copy RD, RA=0
	respFlags := uint16(0x8400) | (flags & 0x0100)
	if !found {
		respFlags |= 3 // NXDOMAIN
	}

	out := make([]byte, 0, qEnd+16)
	out = append(out, req[0], req[1]) // ID
	out = binary.BigEndian.AppendUint16(out, respFlags)
	out = binary.BigEndian.AppendUint16(out, 1) // QDCOUNT

	wantAnswer := found && ip.Is4() && qclass == classIN && (qtype == typeA || qtype == typeANY)
	if wantAnswer {
		out = binary.BigEndian.AppendUint16(out, 1) // ANCOUNT
	} else {
		// For AAAA queries on a known name, return NOERROR with 0 answers so
		// macOS immediately uses the IPv4 A record without NXDOMAIN caching.
		out = binary.BigEndian.AppendUint16(out, 0) // ANCOUNT
	}
	out = binary.BigEndian.AppendUint16(out, 0) // NSCOUNT
	out = binary.BigEndian.AppendUint16(out, 0) // ARCOUNT
	out = append(out, req[12:qEnd]...)          // Echo question

	if wantAnswer {
		ip4 := ip.As4()
		out = append(out, 0xc0, 0x0c) // Pointer to question name at offset 12
		out = binary.BigEndian.AppendUint16(out, typeA)
		out = binary.BigEndian.AppendUint16(out, classIN)
		out = binary.BigEndian.AppendUint32(out, dnsTTLSeconds)
		out = binary.BigEndian.AppendUint16(out, 4)
		out = append(out, ip4[:]...)
	}
	return out
}

func decodeDNSName(msg []byte, offset int) (string, int, bool) {
	var labels []string
	pos := offset
	for pos < len(msg) {
		l := int(msg[pos])
		if l == 0 {
			return strings.Join(labels, "."), pos + 1, true
		}
		if l&0xc0 != 0 {
			return "", 0, false // compression not expected in single question
		}
		pos++
		if pos+l > len(msg) {
			return "", 0, false
		}
		labels = append(labels, string(msg[pos:pos+l]))
		pos += l
	}
	return "", 0, false
}

// LocalServiceHost returns the canonical *.ashore.local hostname for a Service.
func LocalServiceHost(name, namespace string) string {
	return fmt.Sprintf("%s.%s.%s", name, namespace, LocalDomain)
}
