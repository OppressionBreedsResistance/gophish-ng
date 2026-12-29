//go:build unix

package logger

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLogFileIsPrivate(t *testing.T) {
	before := Logger.Out
	defer func() { Logger.Out = before }()
	path := filepath.Join(t.TempDir(), "gophish.log")
	if err := Setup(&Config{Filename: path}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", info.Mode())
	}
}
