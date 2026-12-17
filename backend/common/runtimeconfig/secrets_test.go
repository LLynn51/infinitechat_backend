package runtimeconfig

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSecretFilesAreBoundedAndDoNotLeak(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secret")
	secret := "private-deployment-value"
	if err := os.WriteFile(path, []byte(secret+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RPC_SECRET_FILE", path)
	t.Setenv("RPC_SECRET", "")
	if err := LoadSecretFiles(); err != nil || os.Getenv("RPC_SECRET") != secret {
		t.Fatal("secret file not loaded", err)
	}
	if err := LoadSecretFiles(); err == nil || strings.Contains(err.Error(), secret) {
		t.Fatal("ambiguous source not rejected safely")
	}
	t.Setenv("RPC_SECRET", "")
	if err := os.WriteFile(path, make([]byte, 16385), 0600); err != nil {
		t.Fatal(err)
	}
	if err := LoadSecretFiles(); err == nil {
		t.Fatal("oversized secret accepted")
	}
}
