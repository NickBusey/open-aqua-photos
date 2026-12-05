//go:build darwin || linux

package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallADBCachesVerifiedArchive(t *testing.T) {
	var data bytes.Buffer
	archive := zip.NewWriter(&data)
	for _, name := range []string{"adb", "NOTICE.txt"} {
		file, err := archive.Create("platform-tools/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(file, name); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(data.Bytes())
	}))
	defer server.Close()

	ctx := t.Context()
	directory := filepath.Join(t.TempDir(), "platform-tools")
	target := filepath.Join(directory, "adb")
	if _, err := installADB(ctx, directory, server.URL, strings.Repeat("0", 64)); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("wrong checksum returned %v", err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("unverified executable appeared in the cache: %v", err)
	}

	checksum := fmt.Sprintf("%x", sha256.Sum256(data.Bytes()))
	got, err := installADB(ctx, directory, server.URL, checksum)
	if err != nil || got != target {
		t.Fatalf("installADB returned %q, %v", got, err)
	}
	if content, err := os.ReadFile(target); err != nil || string(content) != "adb" {
		t.Fatalf("cached executable contains %q, %v", content, err)
	}

	server.Close()
	got, err = installADB(ctx, directory, server.URL, checksum)
	if err != nil || got != target {
		t.Fatalf("installADB with the download server offline returned %q, %v", got, err)
	}
}
