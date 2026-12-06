//go:build linux

package sessions

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProcessCWDReadsCurrentProcessDirectory_REQ_TERM_001(t *testing.T) {
	t.Parallel()

	want, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	got, ok := processCWD(os.Getpid())
	if !ok {
		t.Fatal("processCWD(os.Getpid()) returned ok=false")
	}
	if filepath.Clean(got) != filepath.Clean(want) {
		t.Fatalf("processCWD(os.Getpid()) = %q, want %q", got, want)
	}
	if _, ok := processCWD(0); ok {
		t.Fatal("processCWD(0) should return ok=false")
	}
}
