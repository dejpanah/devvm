package stubtest

import (
	"runtime"
	"strings"
	"sync"
	"testing"
)

// RepoFile reads a file by its path from the module's root, whichever
// package's folder the test runs in, and fails the test on a file the
// repo doesn't have.
func TestRepoFile(t *testing.T) {
	if got := RepoFile(t, "internal/stubtest/repo.go"); !strings.Contains(got, "func RepoFile(") {
		t.Errorf("RepoFile read %q, not repo.go", got[:min(len(got), 80)])
	}
	if got := RepoFile(t, "go.mod"); !strings.HasPrefix(got, "module github.com/devvmhq/devvm\n") {
		t.Errorf("RepoFile read %q, not the module's go.mod", got[:min(len(got), 80)])
	}
	f := &fatalTB{TB: t}
	var wg sync.WaitGroup
	wg.Go(func() { RepoFile(f, "no/such/file") })
	wg.Wait()
	if !f.failed {
		t.Error("RepoFile of a missing file didn't fail the test")
	}
}

// fatalTB records a Fatal and ends its goroutine, as testing's does.
type fatalTB struct {
	testing.TB
	failed bool
}

func (f *fatalTB) Helper() {}

func (f *fatalTB) Fatal(...any) {
	f.failed = true
	runtime.Goexit()
}
