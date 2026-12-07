package series

import (
	"encoding/json"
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

func TestResetBaselinePreservesHistoryInsertsGapAndResetsDeltas(t *testing.T) {
	var s State
	t0 := time.Unix(0, 0)

	// Two pre-sleep observations establish both rate and gauge histories.
	s.Observe(t0, []Sample{{
		ID: "a", Name: "web",
		CPUTotal: 1000, SysTotal: 5000, Online: 2,
		Mem: 18 << 20, MemOK: true,
		Rx: 100, Tx: 40, NetOK: true,
	}})
	pre := s.Observe(t0.Add(3*time.Second), []Sample{{
		ID: "a", Name: "web",
		CPUTotal: 1000 + 5e8, SysTotal: 5000 + 1e9, Online: 2,
		Mem: 20 << 20, MemOK: true,
		Rx: 100 + 3000, Tx: 40 + 600, NetOK: true,
	}})
	if pre.Total.CPU != "100%" || pre.Rows[0].Rx != "1000 B/s" || pre.Rows[0].Tx != "200 B/s" {
		t.Fatalf("pre-sleep = %+v row = %+v", pre.Total, pre.Rows[0])
	}

	// Simulate waking from a 4-hour sleep.
	s.ResetBaseline()

	// First post-wake observation has a huge cumulative counter jump across sleep.
	// ResetBaseline must prevent computing a rate across the sleep interval.
	tWake := t0.Add(4 * time.Hour)
	wake1 := s.Observe(tWake, []Sample{{
		ID: "a", Name: "web",
		CPUTotal: 1000 + 5e8 + 9e11, SysTotal: 5000 + 1e9 + 1e12, Online: 2,
		Mem: 22 << 20, MemOK: true,
		Rx: 100 + 3000 + 9e9, Tx: 40 + 600 + 3e9, NetOK: true,
	}})
	if wake1.Total.CPU != "—" || wake1.Total.Rx != "—" || wake1.Total.Tx != "—" {
		t.Fatalf("wake1 rates should be cleared, got %+v", wake1.Total)
	}
	if wake1.Total.Mem != "22 MB" || wake1.Rows[0].Mem != "22 MB" {
		t.Fatalf("wake1 mem = total %s row %s, want 22 MB", wake1.Total.Mem, wake1.Rows[0].Mem)
	}
	if wake1.Rows[0].CPU != "—" || wake1.Rows[0].Rx != "—" || wake1.Rows[0].Tx != "—" {
		t.Fatalf("wake1 row rates should be cleared, got %+v", wake1.Rows[0])
	}

	// History slots at wake1 (4 entries pushed: obs1, obs2, gap, wake1):
	// index 96 = obs1, 97 = obs2, 98 = gap (nil), 99 = wake1.
	if wake1.Total.MemH[96] != float64(18<<20) || wake1.Total.MemH[97] != float64(20<<20) ||
		wake1.Total.MemH[98] != nil || wake1.Total.MemH[99] != float64(22<<20) {
		t.Fatalf("total memH tail = %v", wake1.Total.MemH[96:])
	}
	if wake1.Rows[0].MemH[96] != float64(18<<20) || wake1.Rows[0].MemH[97] != float64(20<<20) ||
		wake1.Rows[0].MemH[98] != nil || wake1.Rows[0].MemH[99] != float64(22<<20) {
		t.Fatalf("row memH tail = %v", wake1.Rows[0].MemH[96:])
	}
	if wake1.Total.CPUH[97] != float64(100) || wake1.Total.CPUH[98] != nil || wake1.Total.CPUH[99] != nil {
		t.Fatalf("total cpuH tail = %v", wake1.Total.CPUH[96:])
	}
	if wake1.Rows[0].RxH[97] != float64(1000) || wake1.Rows[0].RxH[98] != nil || wake1.Rows[0].RxH[99] != nil {
		t.Fatalf("row rxH tail = %v", wake1.Rows[0].RxH[96:])
	}
	if wake1.Rows[0].TxH[97] != float64(200) || wake1.Rows[0].TxH[98] != nil || wake1.Rows[0].TxH[99] != nil {
		t.Fatalf("row txH tail = %v", wake1.Rows[0].TxH[96:])
	}

	// Second post-wake observation computes accurate deltas over the 3-second post-wake interval.
	wake2 := s.Observe(tWake.Add(3*time.Second), []Sample{{
		ID: "a", Name: "web",
		CPUTotal: 1000 + 5e8 + 9e11 + 2.5e8, SysTotal: 5000 + 1e9 + 1e12 + 1e9, Online: 2,
		Mem: 24 << 20, MemOK: true,
		Rx: 100 + 3000 + 9e9 + 1500, Tx: 40 + 600 + 3e9 + 900, NetOK: true,
	}})
	// (2.5e8 / 1e9) * 2 CPUs * 100 = 50%
	if wake2.Total.CPU != "50%" || wake2.Rows[0].CPU != "50%" {
		t.Fatalf("wake2 cpu = total %s row %s, want 50%%", wake2.Total.CPU, wake2.Rows[0].CPU)
	}
	if wake2.Total.Rx != "500 B/s" || wake2.Total.Tx != "300 B/s" {
		t.Fatalf("wake2 total net = %s %s, want 500 B/s 300 B/s", wake2.Total.Rx, wake2.Total.Tx)
	}
	if wake2.Rows[0].Rx != "500 B/s" || wake2.Rows[0].Tx != "300 B/s" {
		t.Fatalf("wake2 row net = %s %s, want 500 B/s 300 B/s", wake2.Rows[0].Rx, wake2.Rows[0].Tx)
	}

	// Verify prior history, sleep gap, and new post-wake rates coexist in order:
	// 95 = obs1, 96 = obs2, 97 = gap, 98 = wake1, 99 = wake2.
	if wake2.Total.CPUH[96] != float64(100) || wake2.Total.CPUH[97] != nil ||
		wake2.Total.CPUH[98] != nil || wake2.Total.CPUH[99] != float64(50) {
		t.Fatalf("wake2 total cpuH tail = %v", wake2.Total.CPUH[95:])
	}
	if wake2.Rows[0].CPUH[96] != float64(100) || wake2.Rows[0].CPUH[97] != nil ||
		wake2.Rows[0].CPUH[98] != nil || wake2.Rows[0].CPUH[99] != float64(50) {
		t.Fatalf("wake2 row cpuH tail = %v", wake2.Rows[0].CPUH[95:])
	}
	if wake2.Total.MemH[95] != float64(18<<20) || wake2.Total.MemH[96] != float64(20<<20) ||
		wake2.Total.MemH[97] != nil || wake2.Total.MemH[98] != float64(22<<20) || wake2.Total.MemH[99] != float64(24<<20) {
		t.Fatalf("wake2 total memH tail = %v", wake2.Total.MemH[95:])
	}
	if wake2.Total.RxH[96] != float64(1000) || wake2.Total.RxH[97] != nil ||
		wake2.Total.RxH[98] != nil || wake2.Total.RxH[99] != float64(500) {
		t.Fatalf("wake2 total rxH tail = %v", wake2.Total.RxH[95:])
	}
	if wake2.Total.TxH[96] != float64(200) || wake2.Total.TxH[97] != nil ||
		wake2.Total.TxH[98] != nil || wake2.Total.TxH[99] != float64(300) {
		t.Fatalf("wake2 total txH tail = %v", wake2.Total.TxH[95:])
	}
}

func TestResetBaselineOnEmptyStateIsNoOp(t *testing.T) {
	var s State
	s.ResetBaseline()
	if s.totalCPU.count != 0 || s.totalMem.count != 0 || s.totalRx.count != 0 || s.totalTx.count != 0 {
		t.Fatalf("empty state gained samples after ResetBaseline: counts = %d %d %d %d",
			s.totalCPU.count, s.totalMem.count, s.totalRx.count, s.totalTx.count)
	}
}

func TestResetBaselineWithZeroContainersInsertsTotalGap(t *testing.T) {
	var s State
	t0 := time.Unix(0, 0)
	s.Observe(t0, nil)
	s.ResetBaseline()
	m := s.Observe(t0.Add(time.Hour), nil)
	// 97 = pre-sleep 0, 98 = gap (nil), 99 = post-wake 0.
	if m.Total.CPUH[97] != float64(0) || m.Total.CPUH[98] != nil || m.Total.CPUH[99] != float64(0) {
		t.Fatalf("total cpuH tail = %v", m.Total.CPUH[97:])
	}
	if m.Total.MemH[97] != float64(0) || m.Total.MemH[98] != nil || m.Total.MemH[99] != float64(0) {
		t.Fatalf("total memH tail = %v", m.Total.MemH[97:])
	}
	if m.Total.RxH[97] != float64(0) || m.Total.RxH[98] != nil || m.Total.RxH[99] != float64(0) {
		t.Fatalf("total rxH tail = %v", m.Total.RxH[97:])
	}
	if m.Total.TxH[97] != float64(0) || m.Total.TxH[98] != nil || m.Total.TxH[99] != float64(0) {
		t.Fatalf("total txH tail = %v", m.Total.TxH[97:])
	}
}

func TestObservePopulatesAndSerializesRowID(t *testing.T) {
	var s State
	m := s.Observe(time.Unix(0, 0), []Sample{
		{ID: "def4567890ab", Name: "web", Mem: 20, MemOK: true},
		{ID: "abc123456789", Name: "web", Mem: 10, MemOK: true},
	})
	if len(m.Rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(m.Rows))
	}
	if m.Rows[0].ID != "abc123456789" || m.Rows[1].ID != "def4567890ab" {
		t.Fatalf("row IDs = [%q %q], want [abc123456789 def4567890ab]", m.Rows[0].ID, m.Rows[1].ID)
	}
	if m.Total.ID != "" {
		t.Fatalf("Total.ID = %q, want empty", m.Total.ID)
	}

	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal model: %v", err)
	}
	var doc struct {
		Total map[string]any   `json:"total"`
		Rows  []map[string]any `json:"rows"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal model: %v", err)
	}
	if _, ok := doc.Total["id"]; ok {
		t.Fatalf("total JSON should omit empty id, got %v", doc.Total["id"])
	}
	if len(doc.Rows) != 2 || doc.Rows[0]["id"] != "abc123456789" || doc.Rows[1]["id"] != "def4567890ab" {
		t.Fatalf("rows JSON IDs = %+v", doc.Rows)
	}
}
