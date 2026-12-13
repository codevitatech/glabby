package fsutil

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func readOwn(t *testing.T, fifo, path string) ([]byte, error) {
	t.Helper()
	return readWithin(t, fifo, func() ([]byte, error) { return ReadOwnFile(path) })
}

func TestReadOwnFileReads(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "f")
	if err := os.WriteFile(file, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(dir, "empty")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{file: "hello", empty: ""} {
		got, err := readOwn(t, "", path)
		if err != nil || string(got) != want {
			t.Fatalf("%s: got %q, %v; want %q", filepath.Base(path), got, err, want)
		}
	}
}

func TestReadOwnFileRefusesLinksAndNonRegular(t *testing.T) {
	dir := t.TempDir()
	reg := filepath.Join(dir, "reg")
	if err := os.WriteFile(reg, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	linkReg := symlinkTo(t, reg, filepath.Join(dir, "link-reg"))
	chainReg := symlinkTo(t, linkReg, filepath.Join(dir, "chain-reg"))
	dangling := symlinkTo(t, filepath.Join(dir, "missing"), filepath.Join(dir, "dangling"))
	loopA, loopB := filepath.Join(dir, "loop-a"), filepath.Join(dir, "loop-b")
	symlinkTo(t, loopB, loopA)
	symlinkTo(t, loopA, loopB)
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}

	cases := map[string]string{
		"link to regular": linkReg,
		"link chain":      chainReg,
		"dangling link":   dangling,
		"link loop":       loopA,
		"directory":       sub,
	}
	var fifo string
	if err := mkfifo(filepath.Join(dir, "fifo")); err == nil {
		fifo = filepath.Join(dir, "fifo")
		cases["fifo"] = fifo
		cases["link to fifo"] = symlinkTo(t, fifo, filepath.Join(dir, "link-fifo"))
	}
	for _, dev := range []string{"/dev/zero", "/dev/null"} {
		if _, err := os.Stat(dev); err == nil {
			cases[dev] = dev
		}
	}
	for name, path := range cases {
		t.Run(name, func(t *testing.T) {
			data, err := readOwn(t, fifo, path)
			if !errors.Is(err, ErrNotRegular) {
				t.Fatalf("err = %v, want ErrNotRegular", err)
			}
			if len(data) != 0 {
				t.Fatalf("read %d bytes", len(data))
			}
		})
	}
}

func TestReadOwnFileRefusesSocket(t *testing.T) {
	sock := listenUnix(t)
	if sock == "" {
		return
	}
	if _, err := readOwn(t, "", sock); !errors.Is(err, ErrNotRegular) {
		t.Fatalf("err = %v, want ErrNotRegular", err)
	}
}

func TestReadOwnFileMissing(t *testing.T) {
	dir := t.TempDir()
	for _, p := range []string{filepath.Join(dir, "none"), filepath.Join(dir, "nodir", "none")} {
		if _, err := readOwn(t, "", p); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s: err = %v, want ErrNotExist", p, err)
		}
	}
}

// TestOpenOwnChecksOpenDescriptor exercises the open step alone, simulating a
// regular file that was swapped for a symlink or a FIFO right after Lstat.
func TestOpenOwnChecksOpenDescriptor(t *testing.T) {
	dir := t.TempDir()
	reg := filepath.Join(dir, "reg")
	if err := os.WriteFile(reg, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := symlinkTo(t, reg, filepath.Join(dir, "link"))
	checkOpen := func(fifo, path string) {
		t.Helper()
		_, err := readWithin(t, fifo, func() ([]byte, error) {
			f, err := openOwn(path)
			if f != nil {
				_ = f.Close()
			}
			return nil, err
		})
		if !errors.Is(err, ErrNotRegular) {
			t.Fatalf("%s: err = %v, want ErrNotRegular", filepath.Base(path), err)
		}
	}
	checkOpen("", link)
	fifo := newFifo(t, dir)
	checkOpen(fifo, fifo)
	checkOpen(fifo, symlinkTo(t, fifo, filepath.Join(dir, "link-fifo")))
}

func TestReadOwnFileBound(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, n int) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, make([]byte, n), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if got, err := ReadOwnFile(write("max", MaxReadSize)); err != nil || len(got) != MaxReadSize {
		t.Fatalf("exactly the limit: len %d, %v", len(got), err)
	}
	got, err := ReadOwnFile(write("over", MaxReadSize+1))
	if !errors.Is(err, ErrTooLarge) || len(got) != 0 {
		t.Fatalf("limit+1: len %d, %v; want ErrTooLarge and no data", len(got), err)
	}
	if err.Error() != "read over: file is too large" {
		t.Fatalf("text = %q", err)
	}
}

func TestReadOwnFileSparseHugeFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "huge")
	if err := os.WriteFile(p, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(p, 64<<20); err != nil {
		t.Skipf("no sparse file: %v", err)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, err := readOwn(t, "", p)
	runtime.ReadMemStats(&after)
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
	if got := after.TotalAlloc - before.TotalAlloc; got > 16<<20 {
		t.Fatalf("allocated %d bytes", got)
	}
}
