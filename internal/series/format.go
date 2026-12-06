package series

import "fmt"

func formatPercent(v float64, ok bool) string {
	if !ok {
		return "—"
	}
	if v < 0.05 {
		return "0%"
	}
	if v >= 10 {
		return fmt.Sprintf("%.0f%%", v)
	}
	return fmt.Sprintf("%.1f%%", v)
}

func formatBytes(v float64, ok bool) string {
	if !ok {
		return "—"
	}
	return formatMagnitude(v, "B", "KB", "MB", "GB", "TB")
}

func formatRate(v float64, ok bool) string {
	if !ok {
		return "—"
	}
	return formatMagnitude(v, "B/s", "KB/s", "MB/s", "GB/s", "TB/s")
}

func formatMagnitude(v float64, units ...string) string {
	i := 0
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	if i == 0 || v >= 10 {
		return fmt.Sprintf("%.0f %s", v, units[i])
	}
	return fmt.Sprintf("%.1f %s", v, units[i])
}
