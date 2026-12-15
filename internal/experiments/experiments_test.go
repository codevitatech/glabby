package experiments

import (
	"slices"
	"testing"
)

func TestKnownSorted(t *testing.T) {
	k := Known()
	if !slices.IsSorted(k) || !slices.Contains(k, Celebrate) || !slices.Contains(k, Play) {
		t.Fatalf("Known() = %v", k)
	}
}

func TestParse(t *testing.T) {
	on, unk := Parse([]string{" celebrate ", "celebrate", "Celebrate", "failure-prompt", "nope", "nope", ""})
	if len(on) != 2 || !on[Celebrate] || !on[FailurePrompt] {
		t.Fatalf("on = %v", on)
	}
	if !slices.Equal(unk, []string{"Celebrate", "nope"}) {
		t.Fatalf("unknown = %v", unk)
	}
}
