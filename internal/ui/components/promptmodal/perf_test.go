package promptmodal

import (
	"fmt"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"gitlab.com/codevita-solutions/glabby/internal/aihandoff"
	"gitlab.com/codevita-solutions/glabby/internal/prompt"
)

// bigLines is the size of a large test job's failed section: the 4 MB log
// that made the preview freeze had 47 761 lines (#221). The relative test
// uses fewer lines: it compares costs, and -race makes the big log slow.
const (
	bigLines      = 50_000
	relativeLines = 10_000
)

func bigInput(n int) prompt.Input {
	lines := make([]string, n)
	for i := range lines {
		switch {
		case i%500 == 0:
			lines[i] = fmt.Sprintf("--- FAIL: TestCase%d (0.01s) error: unexpected status %d", i, i%7)
		case i%997 == 0:
			lines[i] = fmt.Sprintf("    export API_TOKEN=glpat-%020d", i)
		default:
			lines[i] = fmt.Sprintf("=== RUN   TestSomething/case_%d ok  	gitlab.com/group/project/internal/pkg%d	0.%03ds", i, i%40, i%1000)
		}
	}
	return prompt.Input{
		Project: "group/project", Ref: "main", SHA: "0123456789abcdef0123456789abcdef01234567",
		JobName: "test", Stage: "test", FailedSection: "step_script", SectionLines: lines, TotalLines: len(lines),
		CIDefinition: "test:\n  script:\n    - make test\n",
	}
}

func bigModal(n int) *Model {
	m := New(bigInput(n), 0)
	m.deps.AI = &aihandoff.Command{Path: "/bin/tool", Tool: "tool", Args: []string{"{prompt}"}}
	return m
}

// The preview redacts a large log once. Redraws, section toggles and the ask
// key build from that, so all of them together cost less than one more
// redaction (#221: every frame redacted the whole log again).
func TestPreviewWorkAfterOpenIsCheap(t *testing.T) {
	m := bigModal(relativeLines)
	// Opening redacts once and builds once: the yardstick for the rest, which
	// scales with -race and a slow runner alike.
	start := time.Now()
	m.View(120, 40)
	budget := time.Since(start) / 2

	start = time.Now()
	for range 50 {
		m.View(120, 40)
	}
	for range 4 {
		m.HandleKey(tea.KeyMsg{Type: tea.KeyTab})
		m.HandleKey(tea.KeyMsg{Type: tea.KeySpace})
		m.View(120, 40)
	}
	m.applyCI(ciLoadedMsg{raw: []byte("test:\n  script: [make test]\n")})
	m.View(120, 40)
	if _, started := m.ask(); !started {
		t.Fatal("ask refused the big prompt")
	}
	if spent := time.Since(start); spent > budget {
		t.Fatalf("50 redraws, 4 toggles, a CI load and ask took %v; budget %v (half of opening)", spent, budget)
	}
}

func BenchmarkPreviewOpen(b *testing.B) {
	in := bigInput(bigLines)
	for b.Loop() {
		New(in, 0).View(120, 40)
	}
}

func BenchmarkPreviewRedraw(b *testing.B) {
	m := bigModal(bigLines)
	m.View(120, 40)
	for b.Loop() {
		m.View(120, 40)
	}
}

func BenchmarkPreviewAsk(b *testing.B) {
	m := bigModal(bigLines)
	m.View(120, 40)
	for b.Loop() {
		m.ask()
	}
}
