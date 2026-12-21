package state

import "testing"

func TestQADecodeRecentTrailing(t *testing.T) {
	for _, in := range []string{"null {}", "null null", `null {"a":["b"]}`, "null 1", "null\n[]"} {
		if err := decodeRecent([]byte(in), map[string][]string{}); err == nil {
			t.Errorf("%q accepted", in)
		}
	}
	for _, in := range []string{"null", " null\n", "{}", `{"a":["b"]}`} {
		if err := decodeRecent([]byte(in), map[string][]string{}); err != nil {
			t.Errorf("%q: %v", in, err)
		}
	}
}
