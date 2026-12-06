package series

import "testing"

func TestFormatsMatchThePanel(t *testing.T) {
	if got := formatPercent(12, true); got != "12%" {
		t.Fatalf("percent = %s", got)
	}
	if got := formatPercent(1.2, true); got != "1.2%" {
		t.Fatalf("percent = %s", got)
	}
	if got := formatPercent(0, false); got != "—" {
		t.Fatalf("percent = %s", got)
	}
	if got := formatBytes(18<<20, true); got != "18 MB" {
		t.Fatalf("bytes = %s", got)
	}
	if got := formatBytes(1.2*(1<<30), true); got != "1.2 GB" {
		t.Fatalf("bytes = %s", got)
	}
	if got := formatRate(40<<10, true); got != "40 KB/s" {
		t.Fatalf("rate = %s", got)
	}
	if got := formatRate(8<<10, true); got != "8.0 KB/s" && got != "8 KB/s" {
		t.Fatalf("rate = %s", got)
	}
}
