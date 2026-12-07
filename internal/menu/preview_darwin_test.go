//go:build darwin

package menu

import (
	"encoding/json"
	"testing"

	"ashore/internal/series"
)

func TestPreviewFixturesCoverPortBadgeCases(t *testing.T) {
	model := runningFixture()
	data, err := json.Marshal(model)
	if err != nil {
		t.Fatalf("marshal runningFixture: %v", err)
	}
	var decoded series.Model
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal runningFixture: %v", err)
	}

	var hasNone, hasSingle, hasThree, hasOverflow bool
	for _, row := range decoded.Rows {
		switch {
		case len(row.Ports) == 0:
			hasNone = true
		case len(row.Ports) == 1:
			hasSingle = true
		case len(row.Ports) == 3:
			hasThree = true
		case len(row.Ports) > 3:
			hasOverflow = true
		}
	}
	if !hasNone || !hasSingle || !hasThree || !hasOverflow {
		t.Fatalf("runningFixture port coverage: none=%v single=%v three=%v overflow=%v",
			hasNone, hasSingle, hasThree, hasOverflow)
	}

	if _, err := json.Marshal(flatFixture()); err != nil {
		t.Fatalf("marshal flatFixture: %v", err)
	}
}
