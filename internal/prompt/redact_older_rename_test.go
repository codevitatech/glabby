package prompt

import "testing"

// "keys" speaks for its own strings only, not for those of the next list in a
// diff or behind a list that never closed.
func TestPlainListNameEndsAtTheNextKey(t *testing.T) {
	checkGone(t,
		[2]string{"-  \"keys\": [\"a\"],\n+  \"passwords\": [\"hunter2\"],\n", "hunter2"},
		[2]string{"-  \"keys\": [\n-    \"a\"\n-  ]\n+  \"passwords\": [\n+    \"SuperSecret\"\n+  ]\n", "SuperSecret"},
		[2]string{"-  \"key\": [\"env\"]\n+  \"api_keys\": [\"hunter2\"]\n", "hunter2"},
		[2]string{"-  \"keys\": [\"a\"]\n+  API \"keys\": [\"hunter2\"]\n", "hunter2"},
		[2]string{"{\"keys\": [\"a\", \"passwords\": [\"hunter2\"]}", "hunter2"},
		[2]string{"-  \"passwords\": [\"a\"]\n+  \"keys\": [\"SuperSecret\"]\n", "SuperSecret"},
		[2]string{"-  \"keys\": [\"a\", \"tokens\": [\"b\"], \"keys\": [\"SuperSecret\"]\n", "SuperSecret"},
	)
	checkUnchanged(t, "-  \"keys\": [\"enter\"]\n+  \"keys\": [\"escape\"]\n")
}
