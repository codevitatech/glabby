// Package experiments names the opt-in Labs features. A leaf package: both the
// CLI (flag and config validation) and the UI (feature checks) import it.
package experiments

import (
	"slices"
	"strings"
)

const (
	// Celebrate enables the celebration experiment.
	Celebrate = "celebrate"
	// AIHandoff enables the AI handoff experiment.
	AIHandoff = "ai-handoff"
	// FailurePrompt names the failure-prompt experiment.
	FailurePrompt = "failure-prompt"
	// Play enables :play, the game while a pipeline runs.
	Play = "play"
)

// Known returns every experiment name, sorted.
func Known() []string {
	return []string{AIHandoff, Celebrate, FailurePrompt, Play}
}

// Parse splits names into the set of known experiments and the unknown names
// (in input order, without duplicates). Surrounding spaces are ignored, empty
// names are dropped and matching is case-sensitive.
func Parse(names []string) (on map[string]bool, unknown []string) {
	on = map[string]bool{}
	known := Known()
	for _, n := range names {
		n = strings.TrimSpace(n)
		switch {
		case n == "":
		case slices.Contains(known, n):
			on[n] = true
		case !slices.Contains(unknown, n):
			unknown = append(unknown, n)
		}
	}
	return on, unknown
}
