package gitlab

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"testing"

	"gitlab.com/codevita-solutions/glabby/internal/model"
)

// FuzzDownloadHeadersAndSizes checks both download entry points against the
// announced-size rules and the byte cap while preserving encoded file bytes.
func FuzzDownloadHeadersAndSizes(f *testing.F) {
	f.Add(int16(5), uint8(5), uint8(8), []byte("12345"), false)
	f.Add(int16(9), uint8(9), uint8(5), []byte("123456789"), true)
	f.Add(int16(-1), uint8(0), uint8(3), []byte("unknown-length-body"), true)
	f.Add(int16(5), uint8(5), uint8(8), []byte("gzip bytes"), true)

	f.Fuzz(func(t *testing.T, inputLength int16, listedByte, limitByte uint8, body []byte, gzipHeader bool) {
		if len(body) > 64<<10 {
			t.Skip()
		}
		limit := int64(limitByte%64) + 1
		listed := int64(listedByte)
		announced := int64(inputLength)
		if announced < -1 {
			announced = -1
		}
		if announced > 128 {
			announced = 128
		}
		encoding := ""
		if gzipHeader {
			encoding = "gzip"
		}
		artifact := model.Artifact{Type: "archive", Size: listed}
		checkDownloadTarget(t, announced, listed, limit, encoding, body, "artifact", listed, func(c Client) (ArtifactStream, error) {
			return c.DownloadArtifact(context.Background(), testProject, 1, artifact, limit)
		})

		packageUnknown := listed
		if listed == 0 {
			packageUnknown = -1
		}
		file := model.PackageFile{ID: 1, Size: listed}
		checkDownloadTarget(t, announced, listed, limit, encoding, body, "package file", packageUnknown, func(c Client) (ArtifactStream, error) {
			return c.DownloadPackageFile(context.Background(), dlPackage, file, limit)
		})
	})
}

func checkDownloadTarget(
	t *testing.T,
	announced, listed, limit int64,
	encoding string,
	body []byte,
	op string,
	unknownSize int64,
	call func(Client) (ArtifactStream, error),
) {
	t.Helper()
	var acceptEncoding string
	hc := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		acceptEncoding = req.Header.Get("Accept-Encoding")
		header := make(http.Header)
		if encoding != "" {
			header.Set("Content-Encoding", encoding)
		}
		return &http.Response{
			StatusCode:    http.StatusOK,
			Header:        header,
			Body:          io.NopCloser(bytes.NewReader(body)),
			ContentLength: announced,
			Request:       req,
		}, nil
	})}
	c, err := New("https://gitlab.example.com", "fuzz-token", WithHTTPClient(hc))
	if err != nil {
		t.Fatal("create download client")
	}
	stream, err := call(c)
	if acceptEncoding != "identity" {
		t.Fatal("download did not request identity encoding")
	}
	checkDownloadResponse(t, stream, err, op, announced, listed, limit, unknownSize, body)
}

func checkDownloadResponse(
	t *testing.T,
	stream ArtifactStream,
	err error,
	op string,
	announced, listed, limit, unknownSize int64,
	body []byte,
) {
	t.Helper()
	if announced >= 0 && (announced > limit || announced != listed) {
		if err == nil {
			_ = stream.Body.Close()
			t.Fatalf("%s accepted an invalid announced size", op)
		}
		return
	}
	if err != nil {
		t.Fatalf("%s rejected a permitted size: %v", op, err)
	}
	if (announced < 0 && stream.Size != unknownSize) || (announced >= 0 && stream.Size != announced) {
		_ = stream.Body.Close()
		t.Fatalf("%s reported an incorrect size", op)
	}
	got, readErr := io.ReadAll(stream.Body)
	_ = stream.Body.Close()
	if int64(len(got)) > limit {
		t.Fatalf("%s delivered more bytes than its cap", op)
	}
	if readErr == nil && !bytes.Equal(got, body) {
		t.Fatalf("%s changed the downloaded bytes", op)
	}
}
