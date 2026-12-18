package k8s

import (
	"encoding/binary"
	"net/netip"
	"strings"
	"testing"
)

func TestParseAshoreLocalDomain(t *testing.T) {
	cases := []struct {
		in      string
		svc     string
		ns      string
		allowLB bool
		ok      bool
	}{
		{"pg.dev.ashore.local.", "pg", "dev", false, true},
		{"API.STAGING.ASHORE.LOCAL", "api", "staging", false, true},
		{"web.ashore.local", "web", "default", true, true},
		{"a.b.c.ashore.local", "", "", true, true},
		{"ashore.local", "", "", false, false},
		{"example.com", "", "", false, false},
	}
	for _, tc := range cases {
		svc, ns, allowLB, ok := parseAshoreLocalDomain(tc.in)
		if svc != tc.svc || ns != tc.ns || allowLB != tc.allowLB || ok != tc.ok {
			t.Errorf("parseAshoreLocalDomain(%q) = (%q, %q, %v, %v), want (%q, %q, %v, %v)",
				tc.in, svc, ns, allowLB, ok, tc.svc, tc.ns, tc.allowLB, tc.ok)
		}
	}
}

func TestIPAllocatorStickyAndUnique(t *testing.T) {
	a := newIPAllocator()
	m1 := a.Reconcile(map[string]bool{"default/pg": true, "staging/pg": true})
	if len(m1) != 2 {
		t.Fatalf("expected 2 IPs, got %d", len(m1))
	}
	if m1["default/pg"] == m1["staging/pg"] {
		t.Fatalf("expected distinct IPs, both got %s", m1["default/pg"])
	}
	// Sticky across reconciles.
	m2 := a.Reconcile(map[string]bool{"default/pg": true, "staging/pg": true, "default/web": true})
	if m2["default/pg"] != m1["default/pg"] || m2["staging/pg"] != m1["staging/pg"] {
		t.Fatalf("IPs changed unexpectedly: %v -> %v", m1, m2)
	}
	// Release removed key.
	m3 := a.Reconcile(map[string]bool{"default/pg": true})
	if len(m3) != 1 || m3["default/pg"] != m1["default/pg"] {
		t.Fatalf("unexpected m3: %v", m3)
	}
}

func makeDNSQuery(name string, qtype uint16) []byte {
	buf := make([]byte, 12)
	binary.BigEndian.PutUint16(buf[0:2], 0x1234)
	binary.BigEndian.PutUint16(buf[2:4], 0x0100) // RD=1
	binary.BigEndian.PutUint16(buf[4:6], 1)      // QDCOUNT=1
	for _, label := range strings.Split(strings.TrimSuffix(name, "."), ".") {
		buf = append(buf, byte(len(label)))
		buf = append(buf, []byte(label)...)
	}
	buf = append(buf, 0)
	buf = binary.BigEndian.AppendUint16(buf, qtype)
	buf = binary.BigEndian.AppendUint16(buf, 1) // IN
	return buf
}

func TestBuildDNSResponse(t *testing.T) {
	wantIP := netip.MustParseAddr("127.20.0.42")
	lookup := func(qname string) (netip.Addr, bool) {
		if qname == "pg.dev.ashore.local" {
			return wantIP, true
		}
		return netip.Addr{}, false
	}

	// A query -> returns 127.20.0.42
	resp := buildDNSResponse(makeDNSQuery("pg.dev.ashore.local", 1), lookup)
	if len(resp) < 16 {
		t.Fatalf("short response: %d", len(resp))
	}
	if rcode := binary.BigEndian.Uint16(resp[2:4]) & 0x0f; rcode != 0 {
		t.Fatalf("rcode = %d, want 0", rcode)
	}
	if ancount := binary.BigEndian.Uint16(resp[6:8]); ancount != 1 {
		t.Fatalf("ancount = %d, want 1", ancount)
	}
	gotIP := netip.AddrFrom4([4]byte(resp[len(resp)-4:]))
	if gotIP != wantIP {
		t.Fatalf("got IP %s, want %s", gotIP, wantIP)
	}

	// AAAA query for known host -> NOERROR with 0 answers
	resp6 := buildDNSResponse(makeDNSQuery("pg.dev.ashore.local", 28), lookup)
	if rcode := binary.BigEndian.Uint16(resp6[2:4]) & 0x0f; rcode != 0 {
		t.Fatalf("AAAA rcode = %d, want 0", rcode)
	}
	if ancount := binary.BigEndian.Uint16(resp6[6:8]); ancount != 0 {
		t.Fatalf("AAAA ancount = %d, want 0", ancount)
	}

	// Unknown host -> NXDOMAIN
	respNX := buildDNSResponse(makeDNSQuery("missing.dev.ashore.local", 1), lookup)
	if rcode := binary.BigEndian.Uint16(respNX[2:4]) & 0x0f; rcode != 3 {
		t.Fatalf("unknown rcode = %d, want 3 (NXDOMAIN)", rcode)
	}
}
