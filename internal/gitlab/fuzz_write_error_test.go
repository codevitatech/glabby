package gitlab_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"gitlab.com/codevita-solutions/glabby/internal/gitlab"
	"gitlab.com/codevita-solutions/glabby/internal/safecheck"
	"gitlab.com/codevita-solutions/glabby/internal/ui"
)

// writeErrorStatuses are the statuses wrapWriteError words differently:
// 403, 405 and 409 have their own wording, the rest go to otherWriteError.
var writeErrorStatuses = [...]int{400, 403, 405, 409, 422, 500}

// maxWriteErrorText is far above the 512-byte message cap plus the operation
// and status prefix; a longer text means the cap was lost.
const maxWriteErrorText = 1024

type fuzzWriteBody struct {
	status int
	body   []byte
}

// FuzzWriteErrorBodies keeps hostile REST write errors out of terminal text.
// It sends raw body bytes (JSON or not, "message" or "error", strings, arrays
// and objects as values) under each failing status.
func FuzzWriteErrorBodies(f *testing.F) {
	for i, seed := range [][]byte{
		[]byte(`{"message":"ordinary message"}`),
		[]byte(`{"message":"line one\nline two"}`),
		[]byte(`{"message":"\u001b]52;c;payload\u0007\u202e"}`),
		[]byte(`{"message":"\u009b31mhostile\u0085"}`),
		[]byte(`{"error":"\u001b[31mred\u001b[0m"}`),
		[]byte(`{"message":["\u001b[2Jone",{"base":["two\u0007"]}],"error":{"x":1}}`),
		[]byte("\x1b]52;c;raw\a not json \x9b31m"),
	} {
		f.Add(seed, uint8(i))
	}

	var current atomic.Pointer[fuzzWriteBody]
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		b := current.Load()
		w.WriteHeader(b.status)
		_, _ = w.Write(b.body)
	}))
	f.Cleanup(srv.Close)
	c, err := gitlab.New(srv.URL, "fuzz-token", gitlab.WithHTTPClient(srv.Client()))
	if err != nil {
		f.Fatal("create write error client")
	}

	f.Fuzz(func(t *testing.T, body []byte, sel uint8) {
		if len(body) > 64<<10 {
			t.Skip()
		}
		status := writeErrorStatuses[int(sel)%len(writeErrorStatuses)]
		current.Store(&fuzzWriteBody{status: status, body: body})
		err := c.MergeMergeRequest(context.Background(), "acme/project", 1, gitlab.MergeOptions{})
		if err == nil {
			t.Fatalf("status %d was reported as success", status)
		}
		checkWriteErrorText(t, "error", err.Error())
		checkWriteErrorText(t, "ui text", ui.ErrText(err))
	})
}

func checkWriteErrorText(t *testing.T, name, text string) {
	t.Helper()
	if len(text) > maxWriteErrorText {
		t.Fatalf("%s is %d bytes, over the bound", name, len(text))
	}
	if strings.ContainsRune(text, 0x1b) {
		t.Fatalf("%s holds an escape character", name)
	}
	if bad := safecheck.Text(text); bad != "" {
		t.Fatalf("%s contains unsafe character %s", name, bad)
	}
}
