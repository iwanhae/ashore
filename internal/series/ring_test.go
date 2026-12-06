package series

import "testing"

func TestRingRightAlignsAndDropsTheOldest(t *testing.T) {
	var r Ring
	r.Push(1)
	r.Push(2)
	got := r.History()
	if got[98] != float64(1) || got[99] != float64(2) {
		t.Fatalf("tail = %v %v", got[98], got[99])
	}
	for i := 0; i < 98; i++ {
		if got[i] != nil {
			t.Fatalf("index %d = %v, want empty", i, got[i])
		}
	}
	for i := 3; i <= points+5; i++ {
		r.Push(float64(i))
	}
	got = r.History()
	if got[0] != float64(6) || got[99] != float64(points+5) {
		t.Fatalf("window = %v … %v", got[0], got[99])
	}
}
