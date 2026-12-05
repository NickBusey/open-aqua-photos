package main

import (
	"bytes"
	"context"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestFrameStatusUsesPrivateCAAndFallsBack(t *testing.T) {
	manager := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/status" || r.Header.Get("Authorization") != "Bearer local-frame-password" {
			http.Error(w, "wrong path or password", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"apiVersion":1,"uptimeSeconds":32}`))
	}))
	defer manager.Close()
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, manager.URL+"/api/v1/status", http.StatusTemporaryRedirect)
	}))
	defer primary.Close()

	dir := t.TempDir()
	key, ca := filepath.Join(dir, "manager-token"), filepath.Join(dir, "manager-ca.crt")
	if err := os.WriteFile(key, []byte("local-frame-password\n"), 0600); err != nil {
		t.Fatal(err)
	}
	certificate := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: manager.Certificate().Raw})
	if err := os.WriteFile(ca, certificate, 0600); err != nil {
		t.Fatal(err)
	}

	frame := Frame{APIURL: primary.URL, APIFallbackURL: manager.URL, APITokenFile: key, APICAFile: ca}
	status := apiStatus(context.Background(), frame)
	if status.UptimeSeconds == nil || *status.UptimeSeconds != 32 || status.ManagerURL != manager.URL {
		t.Fatalf("unexpected status: %+v", status)
	}
	frame.APIFallbackURL = ""
	if failed := apiStatus(context.Background(), frame); !strings.Contains(failed.Error, "307") {
		t.Fatalf("API client followed a redirect: %+v", failed)
	}
}

func TestThumbnailRetriesWhenTheFirstFrameConnectionTruncatesIt(t *testing.T) {
	jpeg := []byte{0xff, 0xd8, 1, 2, 3, 0xff, 0xd9}
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Content-Length", "7")
		_, _ = w.Write(jpeg[:4])
	}))
	defer primary.Close()
	fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/photos/thumbnail" || r.URL.Query().Get("path") != "nested/photo.jpg" ||
			r.Header.Get("Authorization") != "Bearer test-password" {
			http.Error(w, "wrong path or password", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(jpeg)
	}))
	defer fallback.Close()
	key := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(key, []byte("test-password"), 0600); err != nil {
		t.Fatal(err)
	}
	frame := Frame{APIURL: primary.URL, APIFallbackURL: fallback.URL, APITokenFile: key}
	result, err := fetchFrameMedia(context.Background(), frame, "photos/thumbnail", url.Values{"path": {"nested/photo.jpg"}}, "", 1024)
	if err != nil || !bytes.Equal(result.body, jpeg) {
		t.Fatalf("complete thumbnail = %x, %v", result.body, err)
	}
}

func TestThumbnailCachePersistsAndRevalidates(t *testing.T) {
	jpeg := []byte{0xff, 0xd8, 1, 2, 3, 0xff, 0xd9}
	var requests atomic.Int32
	manager := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("ETag", `"photo-revision"`)
		if r.Header.Get("If-None-Match") == `"photo-revision"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(jpeg)
	}))
	defer manager.Close()
	dir := t.TempDir()
	key := filepath.Join(dir, "key")
	if err := os.WriteFile(key, []byte("test-password"), 0600); err != nil {
		t.Fatal(err)
	}
	cacheDir := filepath.Join(dir, "thumbnails")
	frame := Frame{Host: "aqua-test", APIURL: manager.URL, APITokenFile: key}
	query := url.Values{"path": {"image.jpg"}}
	read := func() {
		t.Helper()
		cache := &frameThumbnailCache{dir: cacheDir}
		reply, err := cache.fetch(t.Context(), frame, query, 1024)
		if err != nil || !bytes.Equal(reply.body, jpeg) {
			t.Fatalf("thumbnail = %x, %v", reply.body, err)
		}
	}
	read()
	read()
	if count := requests.Load(); count != 1 {
		t.Fatalf("fresh cache made %d requests, want 1", count)
	}
	entries, err := os.ReadDir(cacheDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("cache entries = %v, %v", entries, err)
	}
	stale := time.Now().Add(-2 * thumbnailFreshness)
	if err := os.Chtimes(filepath.Join(cacheDir, entries[0].Name()), stale, stale); err != nil {
		t.Fatal(err)
	}
	read()
	read()
	if count := requests.Load(); count != 2 {
		t.Fatalf("expired cache made %d total requests, want 2", count)
	}
}
