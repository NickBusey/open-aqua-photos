package main

import (
	"context"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestFrameUpload(t *testing.T) {
	var requests []string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer frame-secret" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		body, _ := io.ReadAll(r.Body)
		requests = append(requests, r.URL.Query().Get("path")+" by "+r.URL.Query().Get("uploader")+" "+string(body))
		switch r.URL.Query().Get("path") {
		case "exists.jpg":
			http.Error(w, "A photo with that name already exists", http.StatusConflict)
		case "bad.jpg":
			http.Error(w, "The file does not match its image extension", http.StatusBadRequest)
		default:
			w.WriteHeader(http.StatusCreated)
		}
	}))
	defer server.Close()
	down := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "busy", http.StatusServiceUnavailable)
	}))
	defer down.Close()

	dir := t.TempDir()
	ca := writeFile(t, filepath.Join(dir, "ca.crt"), string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})))
	token := writeFile(t, filepath.Join(dir, "token"), "frame-secret\n")
	// Both test servers share one certificate. The fallback address answers when the first is busy.
	frame := Frame{Host: "kitchen", APIURL: down.URL, APIFallbackURL: server.URL, APITokenFile: token, APICAFile: ca}
	client := &frameClient{}
	ctx := context.Background()

	if err := client.upload(ctx, frame, "Email/new.jpg", "Grandma", []byte("jpeg")); err != nil {
		t.Errorf("new photo: %v", err)
	}
	if err := client.upload(ctx, frame, "exists.jpg", "", []byte("jpeg")); err != nil {
		t.Errorf("an existing photo counts as sent: %v", err)
	}
	var refused permanentError
	if err := client.upload(ctx, frame, "bad.jpg", "", []byte("jpeg")); !errors.As(err, &refused) {
		t.Errorf("a refused photo must not be retried: %v", err)
	}
	if requests[0] != "Email/new.jpg by Grandma jpeg" {
		t.Errorf("requests = %q", requests)
	}

	frame.APIFallbackURL = ""
	if err := client.upload(ctx, frame, "later.jpg", "", []byte("jpeg")); err == nil || errors.As(err, &refused) {
		t.Errorf("an unavailable frame must be retried later: %v", err)
	}
	untrusted := Frame{Host: "den", APIURL: server.URL, APITokenFile: token}
	if err := client.upload(ctx, untrusted, "x.jpg", "", []byte("jpeg")); err == nil {
		t.Error("a frame certificate outside the configured CA must be rejected")
	}
}
