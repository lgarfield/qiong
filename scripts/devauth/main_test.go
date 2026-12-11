package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalKey(t *testing.T) {
	dir := t.TempDir()
	first, err := localKey(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := localKey(dir, "")
	if err != nil || first != second || len(first) != 64 {
		t.Fatal("expected the generated key to persist across starts")
	}
	info, err := os.Stat(filepath.Join(dir, "auth-key"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatal("expected the local key file to be accessible only by its owner")
	}
	explicit := strings.Repeat("f", 64)
	got, err := localKey(dir, explicit)
	if err != nil || got != explicit {
		t.Fatal("expected an explicit key to take precedence")
	}
	got, err = localKey(dir, "")
	if err != nil || got != first {
		t.Fatal("expected an explicit key to leave the local file intact")
	}
}
