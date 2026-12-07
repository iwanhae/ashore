package series

import (
	"math"
	"sort"
	"time"
)

// Sample is one container's counters at a single poll.
type Sample struct {
	ID, Name string
	CPUTotal uint64
	SysTotal uint64
	Online   int
	Mem      float64
	MemOK    bool
	Rx, Tx   uint64
	NetOK    bool
	Ports    []uint16
	Missing  bool
}

// Model is the JSON document the menu panel draws.
type Model struct {
	State string `json:"state"`
	Error string `json:"error,omitempty"`
	Total Row    `json:"total"`
	Rows  []Row  `json:"rows"`
}

// Row is one line of current values plus 100-point histories.
type Row struct {
	ID    string   `json:"id,omitempty"`
	Name  string   `json:"name,omitempty"`
	CPU   string   `json:"cpu"`
	Mem   string   `json:"mem"`
	Rx    string   `json:"rx"`
	Tx    string   `json:"tx"`
	Ports []uint16 `json:"ports,omitempty"`
	CPUH  []any    `json:"cpuH"`
	MemH  []any    `json:"memH"`
	RxH   []any    `json:"rxH"`
	TxH   []any    `json:"txH"`
}

type counters struct {
	cpu, sys uint64
	rx, tx   uint64
	at       time.Time
	has      bool
	net      bool
}

type track struct {
	name             string
	ports            []uint16
	cpu, mem, rx, tx Ring
	prev             counters
}

// State keeps per-container histories across polls.
type State struct {
	byID               map[string]*track
	totalCPU, totalMem Ring
	totalRx, totalTx   Ring
}

// Stop drops history and reports the engine as stopped.
func (s *State) Stop() Model {
	*s = State{}
	return Model{State: "stopped"}
}

// Starting reports that the engine process is up and the API is not.
// History is left untouched.
func (s *State) Starting() Model {
	return Model{State: "starting"}
}

// ResetBaseline clears rate counter baselines and inserts a gap into non-empty
// histories so waking from sleep preserves prior charts without computing rates
// across the sleep interval.
func (s *State) ResetBaseline() {
	for _, tr := range s.byID {
		tr.prev = counters{}
		pushGap(&tr.cpu)
		pushGap(&tr.mem)
		pushGap(&tr.rx)
		pushGap(&tr.tx)
	}
	pushGap(&s.totalCPU)
	pushGap(&s.totalMem)
	pushGap(&s.totalRx)
	pushGap(&s.totalTx)
}

func pushGap(r *Ring) {
	if r.count > 0 {
		r.Push(math.NaN())
	}
}

// Observe records one poll. now is the time of this poll, shared by every sample.
func (s *State) Observe(now time.Time, samples []Sample) Model {
	if s.byID == nil {
		s.byID = map[string]*track{}
	}
	seen := make(map[string]bool, len(samples))
	var cpuSum, memSum, rxSum, txSum float64
	cpuOK, memOK, netOK := false, false, false

	for _, sm := range samples {
		if sm.ID == "" {
			continue
		}
		seen[sm.ID] = true
		tr := s.byID[sm.ID]
		if tr == nil {
			tr = &track{}
			s.byID[sm.ID] = tr
		}
		if sm.Name != "" {
			tr.name = sm.Name
		}
		if !sm.Missing || len(sm.Ports) > 0 {
			tr.ports = sm.Ports
		}
		if sm.Missing {
			tr.cpu.Push(math.NaN())
			tr.mem.Push(math.NaN())
			tr.rx.Push(math.NaN())
			tr.tx.Push(math.NaN())
			continue
		}
		if sm.MemOK {
			tr.mem.Push(sm.Mem)
			memSum += sm.Mem
			memOK = true
		} else {
			tr.mem.Push(math.NaN())
		}
		gotCPU, gotNet := false, false
		var pct, rx, tx float64
		if tr.prev.has {
			dt := now.Sub(tr.prev.at).Seconds()
			if dt > 0 && sm.SysTotal >= tr.prev.sys && sm.CPUTotal >= tr.prev.cpu {
				sysD := sm.SysTotal - tr.prev.sys
				cpuD := sm.CPUTotal - tr.prev.cpu
				if sysD > 0 {
					online := sm.Online
					if online <= 0 {
						online = 1
					}
					pct = float64(cpuD) / float64(sysD) * float64(online) * 100
					gotCPU = true
				}
			}
			if dt > 0 && tr.prev.net && sm.NetOK && sm.Rx >= tr.prev.rx && sm.Tx >= tr.prev.tx {
				rx = float64(sm.Rx-tr.prev.rx) / dt
				tx = float64(sm.Tx-tr.prev.tx) / dt
				gotNet = true
			}
		}
		if gotCPU {
			tr.cpu.Push(pct)
			cpuSum += pct
			cpuOK = true
		} else {
			tr.cpu.Push(math.NaN())
		}
		if gotNet {
			tr.rx.Push(rx)
			tr.tx.Push(tx)
			rxSum += rx
			txSum += tx
			netOK = true
		} else {
			tr.rx.Push(math.NaN())
			tr.tx.Push(math.NaN())
		}
		tr.prev.cpu = sm.CPUTotal
		tr.prev.sys = sm.SysTotal
		tr.prev.at = now
		tr.prev.has = true
		if sm.NetOK {
			tr.prev.rx = sm.Rx
			tr.prev.tx = sm.Tx
			tr.prev.net = true
		}
	}
	for id := range s.byID {
		if !seen[id] {
			delete(s.byID, id)
		}
	}

	if len(samples) == 0 {
		s.totalCPU.Push(0)
		s.totalMem.Push(0)
		s.totalRx.Push(0)
		s.totalTx.Push(0)
		cpuSum, memSum, rxSum, txSum = 0, 0, 0, 0
		cpuOK, memOK, netOK = true, true, true
	} else {
		pushSum(&s.totalCPU, cpuSum, cpuOK)
		pushSum(&s.totalMem, memSum, memOK)
		pushSum(&s.totalRx, rxSum, netOK)
		pushSum(&s.totalTx, txSum, netOK)
	}

	ids := make([]string, 0, len(s.byID))
	for id := range s.byID {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		ni, nj := s.byID[ids[i]].name, s.byID[ids[j]].name
		if ni != nj {
			return ni < nj
		}
		return ids[i] < ids[j]
	})
	rows := make([]Row, 0, len(ids))
	for _, id := range ids {
		rows = append(rows, rowFrom(id, s.byID[id]))
	}
	return Model{
		State: "running",
		Total: Row{
			CPU:  formatPercent(cpuSum, cpuOK),
			Mem:  formatBytes(memSum, memOK),
			Rx:   formatRate(rxSum, netOK),
			Tx:   formatRate(txSum, netOK),
			CPUH: s.totalCPU.History(),
			MemH: s.totalMem.History(),
			RxH:  s.totalRx.History(),
			TxH:  s.totalTx.History(),
		},
		Rows: rows,
	}
}

func pushSum(r *Ring, v float64, ok bool) {
	if ok {
		r.Push(v)
		return
	}
	r.Push(math.NaN())
}

func rowFrom(id string, tr *track) Row {
	cpu, cpuOK := last(tr.cpu)
	mem, memOK := last(tr.mem)
	rx, rxOK := last(tr.rx)
	tx, txOK := last(tr.tx)
	return Row{
		ID:    id,
		Name:  tr.name,
		CPU:   formatPercent(cpu, cpuOK),
		Mem:   formatBytes(mem, memOK),
		Rx:    formatRate(rx, rxOK),
		Tx:    formatRate(tx, txOK),
		Ports: tr.ports,
		CPUH:  tr.cpu.History(),
		MemH:  tr.mem.History(),
		RxH:   tr.rx.History(),
		TxH:   tr.tx.History(),
	}
}

func last(r Ring) (float64, bool) {
	if r.count == 0 {
		return 0, false
	}
	i := r.next - 1
	if i < 0 {
		i = points - 1
	}
	v := r.buf[i]
	if math.IsNaN(v) {
		return 0, false
	}
	return v, true
}
