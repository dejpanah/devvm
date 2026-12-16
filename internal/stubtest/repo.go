package stubtest

import (
	"os"
	"path/filepath"
	"testing"
)

// RepoFile is one of the repo's files, by its slash-separated path from
// the module's root, for a test that checks a file devvm ships or runs
// against the code: a unit, a script, a pin.
func RepoFile(t testing.TB, path string) string {
	t.Helper()
	root, err := moduleRoot()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path))) //nolint:gosec // the repo's own files
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
