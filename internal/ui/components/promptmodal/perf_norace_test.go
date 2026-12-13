//go:build !race

package promptmodal

import (
	"testing"
	"time"
)

// Absolute budgets for the 50 000-line log, without the race detector (it
// slows everything 5-10x; CI runs the relative test in perf_test.go). Opening
// redacts the log once (~0.9 s on a laptop for 4 MB); a redraw takes ~0.07 ms
// and ask ~2 ms. The budgets are wide so a loaded machine does not fail them;
// the old code took 865 ms per redraw.
func TestPreviewTimeBudgets(t *testing.T) {
	if testing.Short() {
		t.Skip("timing test")
	}
	m := bigModal(bigLines)
	start := time.Now()
	m.View(120, 40)
	if open := time.Since(start); open > 10*time.Second {
		t.Fatalf("opening the preview took %v, budget 10s", open)
	}
	start = time.Now()
	m.View(120, 40)
	if redraw := time.Since(start); redraw > 100*time.Millisecond {
		t.Fatalf("a redraw took %v, budget 100ms", redraw)
	}
	start = time.Now()
	if _, started := m.ask(); !started {
		t.Fatal("ask refused the big prompt")
	}
	if ask := time.Since(start); ask > time.Second {
		t.Fatalf("ask took %v, budget 1s", ask)
	}
}
