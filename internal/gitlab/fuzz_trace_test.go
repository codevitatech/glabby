package gitlab

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"testing"
)

// FuzzJobTraceRangeOffsets checks the response bytes and next offset for each
// supported Range response without allocating a trace-sized fixture.
func FuzzJobTraceRangeOffsets(f *testing.F) {
	f.Add(uint8(0), int64(-1), []byte("hello world"))
	f.Add(uint8(1), int64(4), []byte("trace"))
	f.Add(uint8(2), int64(99), []byte("done"))

	f.Fuzz(func(t *testing.T, mode uint8, inputOffset int64, body []byte) {
		if len(body) > 64<<10 {
			t.Skip()
		}
		offset, wantOffset := traceOffsets(inputOffset, len(body))
		status := traceStatus(mode)
		var gotRange string
		hc := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			gotRange = req.Header.Get("Range")
			return &http.Response{
				StatusCode:    status,
				Header:        make(http.Header),
				Body:          io.NopCloser(bytes.NewReader(body)),
				ContentLength: int64(len(body)),
				Request:       req,
			}, nil
		})}
		c, err := New("https://gitlab.example.com", "fuzz-token", WithHTTPClient(hc))
		if err != nil {
			t.Fatal("create trace client")
		}

		got, next, err := c.JobTrace(context.Background(), testProject, 1, offset)
		if err != nil {
			t.Fatalf("JobTrace returned an error for status %d", status)
		}
		if gotRange != fmt.Sprintf("bytes=%d-", wantOffset) {
			t.Fatal("JobTrace sent an incorrect Range offset")
		}
		checkTraceResult(t, status, body, wantOffset, got, next)
	})
}

func traceOffsets(input int64, bodyLen int) (int64, int64) {
	if input < 0 {
		return input, 0
	}
	offset := input % int64(bodyLen+2)
	return offset, offset
}

func traceStatus(mode uint8) int {
	switch mode % 3 {
	case 1:
		return http.StatusPartialContent
	case 2:
		return http.StatusRequestedRangeNotSatisfiable
	default:
		return http.StatusOK
	}
}

func checkTraceResult(t *testing.T, status int, body []byte, offset int64, got []byte, next int64) {
	t.Helper()
	switch status {
	case http.StatusPartialContent:
		if !bytes.Equal(got, body) || next != offset+int64(len(body)) {
			t.Fatal("206 response bytes or next offset do not match")
		}
	case http.StatusOK:
		var want []byte
		if offset < int64(len(body)) {
			want = body[offset:]
		}
		if !bytes.Equal(got, want) || next != int64(len(body)) {
			t.Fatal("200 response bytes or next offset do not match")
		}
	case http.StatusRequestedRangeNotSatisfiable:
		if got != nil || next != offset {
			t.Fatal("416 response changed the trace offset")
		}
	}
}
