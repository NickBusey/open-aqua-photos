package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPhotoBatchUsesOnlySelectedFilesAndDestinations(t *testing.T) {
	dir := t.TempDir()
	first, second := filepath.Join(dir, "one.jpg"), filepath.Join(dir, "two.PNG")
	clip := filepath.Join(dir, "one.MOV")
	token := filepath.Join(dir, "access-key")
	for name, contents := range map[string]string{first: "still 1", second: "still 2", clip: "motion", token: "upload-test"} {
		if err := os.WriteFile(name, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	batch, err := prepareUpload([]string{first, clip, second})
	if err != nil || len(batch) != 2 || !batch[0].HasMotion || batch[1].HasMotion {
		t.Fatalf("photo batch = %+v, %v", batch, err)
	}
	newDestination := func(reject string) (*httptest.Server, <-chan string) {
		received := make(chan string, 4)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer upload-test" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			if r.URL.Path == "/api/v1/status" {
				_, _ = io.WriteString(w, `{"apiVersion":1}`)
				return
			}
			data, _ := io.ReadAll(r.Body)
			if r.Method != http.MethodPut || !bytes.Contains(data, []byte("still")) && string(data) != "motion" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if r.URL.Path == "/api/v1/photos/file" && r.URL.Query().Get("uploader") != "Example uploader" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			name := r.URL.Query().Get("path")
			if name == reject {
				http.Error(w, "already exists", http.StatusConflict)
				return
			}
			received <- name + ":" + string(data)
			w.WriteHeader(http.StatusCreated)
		}))
		t.Cleanup(server.Close)
		return server, received
	}
	firstFrame, sentToFirst := newDestination("")
	secondFrame, sentToSecond := newDestination("two.PNG")
	inventory := filepath.Join(dir, "frames.json")
	data, err := json.Marshal([]Frame{
		{Name: "First frame", Host: "frame-one", APIURL: firstFrame.URL, APITokenFile: token},
		{Name: "Second frame", Host: "frame-two", APIURL: secondFrame.URL, APITokenFile: token},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(inventory, data, 0600); err != nil {
		t.Fatal(err)
	}
	service := FrameService{inventory: inventory, uploads: map[string]uploadSelection{
		batch[0].ID: batch[0], batch[1].ID: batch[1],
	}}
	ids := []string{batch[0].ID, batch[1].ID}
	if result, err := service.UploadPhotos(context.Background(), "frame-one", ids, "Example uploader"); err != nil || result.Sent != 2 || len(result.Errors) != 0 {
		t.Fatalf("first frame upload = %+v, %v", result, err)
	}
	if len(sentToFirst) != 3 || len(sentToSecond) != 0 {
		t.Fatalf("unexpected deliveries after uploading to the first frame: %d, %d", len(sentToFirst), len(sentToSecond))
	}
	if result, err := service.UploadPhotos(context.Background(), "frame-two", ids, "Example uploader"); err != nil || result.Sent != 1 ||
		len(result.Errors) != 1 || !strings.Contains(result.Errors[0], "two.PNG") {
		t.Fatalf("second frame upload = %+v, %v", result, err)
	}
	if len(sentToSecond) != 2 {
		t.Fatalf("unexpected deliveries after uploading to the second frame: %d", len(sentToSecond))
	}
	if _, err := service.UploadPhotos(context.Background(), "frame-one", []string{first}, ""); err == nil {
		t.Fatal("accepted a filesystem path as an upload ID")
	}
}
