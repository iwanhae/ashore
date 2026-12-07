package series

import (
	"slices"
	"testing"
	"time"
)

func TestObserveRatesAndRightEdge(t *testing.T) {
	var s State
	t0 := time.Unix(0, 0)
	first := s.Observe(t0, []Sample{{
		ID: "a", Name: "web",
		CPUTotal: 1000, SysTotal: 5000, Online: 2,
		Mem: 18 << 20, MemOK: true,
		Rx: 100, Tx: 40, NetOK: true,
	}})
	if first.State != "running" || first.Total.Mem != "18 MB" || first.Total.CPU != "—" {
		t.Fatalf("first = %+v", first.Total)
	}
	if len(first.Rows) != 1 || first.Rows[0].Name != "web" || first.Rows[0].Rx != "—" {
		t.Fatalf("row = %+v", first.Rows)
	}

	second := s.Observe(t0.Add(3*time.Second), []Sample{{
		ID: "a", Name: "web",
		CPUTotal: 1000 + 5e8, SysTotal: 5000 + 1e9, Online: 2,
		Mem: 20 << 20, MemOK: true,
		Rx: 100 + 3000, Tx: 40 + 600, NetOK: true,
	}})
	// (5e8 / 1e9) * 2 CPUs * 100 = 100%
	if second.Total.CPU != "100%" {
		t.Fatalf("cpu = %s", second.Total.CPU)
	}
	if second.Total.Mem != "20 MB" {
		t.Fatalf("mem = %s", second.Total.Mem)
	}
	if second.Rows[0].Rx != "1000 B/s" || second.Rows[0].Tx != "200 B/s" {
		t.Fatalf("net = %s %s", second.Rows[0].Rx, second.Rows[0].Tx)
	}
	if second.Total.CPUH[99] != float64(100) || second.Total.CPUH[0] != nil {
		t.Fatalf("history tail/head = %v %v", second.Total.CPUH[0], second.Total.CPUH[99])
	}
}

func TestObserveEmptyIsZeroAndStopClears(t *testing.T) {
	var s State
	m := s.Observe(time.Unix(0, 0), nil)
	if m.Total.CPU != "0%" || m.Total.Mem != "0 B" || len(m.Rows) != 0 {
		t.Fatalf("empty = %+v rows %d", m.Total, len(m.Rows))
	}
	s.Observe(time.Unix(3, 0), []Sample{{ID: "a", Name: "web", Mem: 10, MemOK: true}})
	stopped := s.Stop()
	if stopped.State != "stopped" || len(s.byID) != 0 {
		t.Fatalf("stop = %+v tracks %d", stopped, len(s.byID))
	}
}

func TestObserveSortsAndReturnsAllRows(t *testing.T) {
	var s State
	samples := make([]Sample, 0, 8)
	for _, name := range []string{"m", "a", "z", "b", "c", "d", "e", "f"} {
		samples = append(samples, Sample{ID: name, Name: name, Mem: 1, MemOK: true})
	}
	m := s.Observe(time.Unix(0, 0), samples)
	if len(m.Rows) != 8 {
		t.Fatalf("rows = %d, want 8", len(m.Rows))
	}
	if m.Rows[0].Name != "a" || m.Rows[1].Name != "b" || m.Rows[7].Name != "z" {
		t.Fatalf("order = %s %s %s", m.Rows[0].Name, m.Rows[1].Name, m.Rows[7].Name)
	}
	samples[1].Ports = []uint16{9001}
	m = s.Observe(time.Unix(1, 0), samples)
	if len(m.Rows[0].Ports) != 1 || m.Rows[0].Ports[0] != 9001 {
		t.Fatalf("ports = %v, want [9001]", m.Rows[0].Ports)
	}
}

func TestObservePortsWithMissingSamples(t *testing.T) {
	var s State
	t0 := time.Unix(0, 0)

	// Missing sample carrying ports from /containers/json still populates row ports.
	m := s.Observe(t0, []Sample{{
		ID: "a", Name: "web",
		Ports:   []uint16{8080, 9001},
		Missing: true,
	}})
	if !slices.Equal(m.Rows[0].Ports, []uint16{8080, 9001}) {
		t.Fatalf("missing with ports = %v, want [8080 9001]", m.Rows[0].Ports)
	}

	// Bare missing sample does not wipe previously observed ports.
	m = s.Observe(t0.Add(time.Second), []Sample{{
		ID: "a", Name: "web",
		Missing: true,
	}})
	if !slices.Equal(m.Rows[0].Ports, []uint16{8080, 9001}) {
		t.Fatalf("bare missing wiped ports = %v, want [8080 9001]", m.Rows[0].Ports)
	}

	// Non-missing sample updates ports (including clearing them when empty).
	m = s.Observe(t0.Add(2*time.Second), []Sample{{
		ID: "a", Name: "web",
		Mem: 10, MemOK: true,
		Ports: []uint16{443},
	}})
	if !slices.Equal(m.Rows[0].Ports, []uint16{443}) {
		t.Fatalf("updated ports = %v, want [443]", m.Rows[0].Ports)
	}

	m = s.Observe(t0.Add(3*time.Second), []Sample{{
		ID: "a", Name: "web",
		Mem: 10, MemOK: true,
	}})
	if len(m.Rows[0].Ports) != 0 {
		t.Fatalf("cleared ports = %v, want empty", m.Rows[0].Ports)
	}
}
