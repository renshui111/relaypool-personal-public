package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckPackage(t *testing.T) {
	dir := t.TempDir()
	data := filepath.Join(dir, "unused")
	t.Setenv("RELAYPOOL_DATA_DIR", data)
	t.Setenv("RELAYPOOL_PROXY_URL", "http://user:private-value@127.0.0.1:10000")
	var out bytes.Buffer
	if err := checkPackage("", &out); err != nil || !strings.Contains(out.String(), `"ok":true`) || strings.Contains(out.String(), "private-value") {
		t.Fatal("check failed or exposed config", err)
	}
	if _, err := os.Stat(data); !os.IsNotExist(err) {
		t.Fatal("unexpected state created")
	}
	if checkPackage(filepath.Join(dir, "absent"), &out) == nil {
		t.Fatal("accepted missing config")
	}
}
