package series

import "math"

const points = 100

// Ring is the last 100 samples. A NaN sample is a gap.
type Ring struct {
	buf   [points]float64
	next  int
	count int
}

func (r *Ring) Push(v float64) {
	r.buf[r.next] = v
	r.next = (r.next + 1) % points
	if r.count < points {
		r.count++
	}
}

// History returns 100 slots, oldest at the left. Slots that have not been
// written yet are nil so the chart leaves the left side empty.
func (r *Ring) History() []any {
	out := make([]any, points)
	if r.count == 0 {
		return out
	}
	start := (r.next - r.count + points) % points
	base := points - r.count
	for i := 0; i < r.count; i++ {
		v := r.buf[(start+i)%points]
		if math.IsNaN(v) {
			continue
		}
		out[base+i] = v
	}
	return out
}
