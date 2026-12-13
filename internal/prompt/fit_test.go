package prompt

import (
	"errors"
	"reflect"
	"runtime"
	"testing"
)

func TestFitDropsInOrder(t *testing.T) {
	in := testInput()
	opt := Options{CIDefinition: true, ChangedFiles: true}

	withoutFiles := opt
	withoutFiles.ChangedFiles = false
	withoutDefinition := withoutFiles
	withoutDefinition.CIDefinition = false

	firstLimit := len(Build(in, Options{CIDefinition: true, MaxTokens: 1}).Text)
	result, err := Fit(in, opt, firstLimit)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(result.Dropped, []string{"changed files"}) {
		t.Fatalf("Fit().Dropped = %q, want [changed files]", result.Dropped)
	}
	if !result.Trimmed || len(result.Text) > firstLimit {
		t.Fatalf("Fit() = {Trimmed: %t, bytes: %d}, want trimmed text within %d bytes", result.Trimmed, len(result.Text), firstLimit)
	}

	withoutDefinition.MaxTokens = 1
	secondLimit := len(Build(in, withoutDefinition).Text)
	result, err = Fit(in, opt, secondLimit)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"changed files", "CI job definition"}; !reflect.DeepEqual(result.Dropped, want) {
		t.Fatalf("Fit().Dropped = %q, want %q", result.Dropped, want)
	}
	if len(result.Text) > secondLimit {
		t.Fatalf("Fit() returned %d bytes, over %d-byte limit", len(result.Text), secondLimit)
	}

	_, err = Fit(in, opt, 1)
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("Fit() error = %v, want ErrTooLarge", err)
	}
}

func TestMaxArgByOS(t *testing.T) {
	if MaxArgUnix != 102400 {
		t.Errorf("MaxArgUnix = %d, want 102400", MaxArgUnix)
	}
	if MaxArgWindows != 24576 {
		t.Errorf("MaxArgWindows = %d, want 24576", MaxArgWindows)
	}
	want := MaxArgUnix
	if runtime.GOOS == "windows" {
		want = MaxArgWindows
	}
	if got := MaxArg(); got != want {
		t.Errorf("MaxArg() = %d on %s, want %d", got, runtime.GOOS, want)
	}
}
