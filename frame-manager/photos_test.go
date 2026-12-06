package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestMotionClipMovesWithItsPhoto(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := root.WriteFile("original.jpg", []byte("still"), 0600); err != nil {
		t.Fatal(err)
	}
	handler := (&manager{root: root}).routes(fstest.MapFS{})
	request := func(method, url, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		reply := httptest.NewRecorder()
		handler.ServeHTTP(reply, httptest.NewRequest(method, url, strings.NewReader(body)))
		if reply.Code != want {
			t.Fatalf("%s %s = %d, want %d: %s", method, url, reply.Code, want, reply.Body.String())
		}
		return reply
	}
	const motion = "/api/v1/photos/motion?path=original.jpg&extension=.mov"
	const clip = "\x00\x00\x00\x10ftypqt  \x00\x00\x00\x00"
	request("PUT", motion, "invalid", http.StatusBadRequest)
	request("PUT", motion, clip, http.StatusCreated)
	request("PUT", motion, clip, http.StatusConflict)
	request("PATCH", "/api/v1/photos/file?path=original.jpg", `{"name":"renamed.jpg"}`, http.StatusNoContent)
	request("DELETE", "/api/v1/photos/file?path=renamed.jpg", "", http.StatusNoContent)

	var trash struct{ Photos []photoEntry }
	list := request("GET", "/api/v1/photos?trash=1", "", http.StatusOK)
	if err := json.Unmarshal(list.Body.Bytes(), &trash); err != nil || len(trash.Photos) != 1 {
		t.Fatalf("expected one photo in trash: %s", list.Body.String())
	}
	request("POST", "/api/v1/photos/restore?"+url.Values{"path": {trash.Photos[0].Path}}.Encode(), "", http.StatusNoContent)
	got, err := root.ReadFile("renamed.jpg.mov")
	if err != nil || string(got) != clip {
		t.Fatalf("restored motion clip = %q, %v", got, err)
	}
}

func TestLocalAndNetBirdHostsRequireTheSamePassword(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	digest := sha256.Sum256([]byte("test-password"))
	app := (&manager{name: "Test frame", root: root}).routes(fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte("<title>Aqua Manager</title>")},
	})
	handler := accessGuard{hash: digest[:], host: "frame.netbird.example", ip: "192.0.2.20", port: "8787", tls: true}.wrap(app)
	for _, host := range []string{"192.0.2.20", "frame.netbird.example"} {
		for _, endpoint := range []string{"/", "/api/v1/photos"} {
			request := httptest.NewRequest("GET", "https://"+host+":8787"+endpoint, nil)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusUnauthorized {
				t.Fatalf("%s%s anonymously = %d", host, endpoint, response.Code)
			}
			request.SetBasicAuth("aqua", "test-password")
			response = httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusOK {
				t.Fatalf("%s%s with password = %d", host, endpoint, response.Code)
			}
		}
	}
	request := httptest.NewRequest("DELETE", "https://192.0.2.20:8787/api/v1/photos/file?path=sample.png", nil)
	request.Header.Set("Origin", "https://elsewhere.example")
	request.SetBasicAuth("aqua", "test-password")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("cross-origin mutation = %d", response.Code)
	}
}

func TestThumbnailCacheTracksPhotoChanges(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	cache := &thumbnailCache{dir: t.TempDir(), slot: make(chan struct{}, 1)}
	handler := (&manager{root: root, thumbs: cache}).routes(fstest.MapFS{})
	const name = "photo.png"
	const endpoint = "/api/v1/photos/thumbnail?path=" + name
	request := func(method, url, etag string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, url, nil)
		r.Header.Set("If-None-Match", etag)
		reply := httptest.NewRecorder()
		handler.ServeHTTP(reply, r)
		return reply
	}
	writePhoto := func(blue uint8, modified time.Time) {
		t.Helper()
		var source bytes.Buffer
		photo := image.NewRGBA(image.Rect(0, 0, 800, 600))
		for y := 0; y < 600; y++ {
			for x := 0; x < 800; x++ {
				photo.SetRGBA(x, y, color.RGBA{B: blue, A: 255})
			}
		}
		if err := png.Encode(&source, photo); err != nil {
			t.Fatal(err)
		}
		filename := filepath.Join(dir, name)
		if err := os.WriteFile(filename, source.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(filename, modified, modified); err != nil {
			t.Fatal(err)
		}
	}
	modified := time.Now()
	writePhoto(220, modified)
	first := request(http.MethodGet, endpoint, "")
	if first.Code != http.StatusOK || first.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("thumbnail = %d %s", first.Code, first.Header().Get("Content-Type"))
	}
	preview, err := jpeg.DecodeConfig(bytes.NewReader(first.Body.Bytes()))
	if err != nil || preview.Width != 384 || preview.Height != 288 {
		t.Fatalf("thumbnail dimensions = %dx%d, %v", preview.Width, preview.Height, err)
	}
	saved, err := os.ReadFile(cache.filename(name))
	if err != nil || len(saved) < sha256.Size || !bytes.Equal(saved[sha256.Size:], first.Body.Bytes()) {
		t.Fatalf("thumbnail was not cached: %v", err)
	}
	etag := first.Header().Get("ETag")
	if reply := request(http.MethodGet, endpoint, etag); reply.Code != http.StatusNotModified {
		t.Fatalf("conditional request = %d", reply.Code)
	}
	writePhoto(30, modified.Add(time.Second))
	if reply := request(http.MethodGet, endpoint, etag); reply.Code != http.StatusOK || bytes.Equal(reply.Body.Bytes(), first.Body.Bytes()) {
		t.Fatalf("thumbnail after replacing source = %d", reply.Code)
	}
	if reply := request(http.MethodDelete, "/api/v1/photos/file?path="+name, ""); reply.Code != http.StatusNoContent {
		t.Fatalf("moving photo to Trash = %d", reply.Code)
	}
	if _, err := os.Stat(cache.filename(name)); !os.IsNotExist(err) {
		t.Fatalf("old thumbnail remained after moving source: %v", err)
	}
	if reply := request(http.MethodGet, endpoint, ""); reply.Code != http.StatusNotFound {
		t.Fatalf("requesting thumbnail after moving source = %d", reply.Code)
	}
}

func TestPhotoLifecycle(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	handler := (&manager{root: root}).routes(fstest.MapFS{})
	call := func(method, endpoint string, body io.Reader, code int) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(method, endpoint, body)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != code {
			t.Fatalf("%s %s: %d %s, want %d", method, endpoint, response.Code, response.Body, code)
		}
		return response
	}

	var photo bytes.Buffer
	if err := png.Encode(&photo, image.NewRGBA(image.Rect(0, 0, 3, 3))); err != nil {
		t.Fatal(err)
	}
	const file = "/api/v1/photos/file?path=nested/sample.png"
	const author = "María Rivera"
	const uploaded = "nested/sample.png"
	attributed := file + "&uploader=" + url.QueryEscape(author)
	call("PUT", attributed, strings.NewReader("invalid image"), http.StatusBadRequest)
	if _, err := root.Stat(photoInfoPath(uploaded)); !os.IsNotExist(err) {
		t.Fatalf("invalid upload created metadata: %v", err)
	}
	call("PUT", attributed, bytes.NewReader(photo.Bytes()), http.StatusCreated)
	call("PUT", file, bytes.NewReader(photo.Bytes()), http.StatusConflict)
	call("PUT", "/api/v1/photos/file?path=../outside.png", bytes.NewReader(photo.Bytes()), http.StatusBadRequest)
	call("PATCH", file, bytes.NewBufferString(`{"name":"renamed.png"}`), http.StatusNoContent)

	const renamed = "/api/v1/photos/file?path=nested/renamed.png"
	response := call("GET", renamed, nil, http.StatusOK)
	if !bytes.Equal(response.Body.Bytes(), photo.Bytes()) {
		t.Fatal("download did not match the upload")
	}
	call("DELETE", renamed, nil, http.StatusNoContent)
	call("GET", renamed, nil, http.StatusNotFound)

	list := call("GET", "/api/v1/photos?trash=1", nil, http.StatusOK)
	var album struct {
		Photos []photoEntry `json:"photos"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &album); err != nil || len(album.Photos) != 1 {
		t.Fatalf("Trash listing = %+v, %v", album, err)
	}
	call("POST", "/api/v1/photos/restore?path="+album.Photos[0].Path, nil, http.StatusNoContent)
	call("GET", renamed, nil, http.StatusOK)
	var record struct {
		Uploader string `json:"uploader"`
		Size     int64  `json:"size"`
		Modified int64  `json:"modified"`
	}
	data, err := root.ReadFile(photoInfoPath("nested/renamed.png"))
	stat, statErr := root.Stat("nested/renamed.png")
	if err != nil || statErr != nil || json.Unmarshal(data, &record) != nil ||
		record.Uploader != author || record.Size != stat.Size() || record.Modified != stat.ModTime().Unix() {
		t.Fatalf("uploader record after rename and restore: %s [%v, %v]", data, err, statErr)
	}
	if _, err := root.Stat(photoInfoPath(uploaded)); !os.IsNotExist(err) {
		t.Fatalf("rename left the original uploader record: %v", err)
	}
}

func TestTinyPreviewPopulatesTheNextAlbumPage(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	photo, err := root.Create("photo.png")
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(photo, image.NewRGBA(image.Rect(0, 0, 800, 600))); err != nil {
		photo.Close()
		t.Fatal(err)
	}
	if err := photo.Close(); err != nil {
		t.Fatal(err)
	}
	cache := &thumbnailCache{dir: t.TempDir(), slot: make(chan struct{}, 1)}
	app := (&manager{root: root, thumbs: cache}).routes(fstest.MapFS{})
	get := func(route string) *httptest.ResponseRecorder {
		t.Helper()
		response := httptest.NewRecorder()
		app.ServeHTTP(response, httptest.NewRequest(http.MethodGet, route, nil))
		if response.Code != http.StatusOK {
			t.Fatalf("GET %s = %d", route, response.Code)
		}
		return response
	}
	thumbnail := "/api/v1/photos/thumbnail?path=photo.png"
	preview := get(thumbnail + "&size=preview")
	full := get(thumbnail)
	config, err := jpeg.DecodeConfig(bytes.NewReader(preview.Body.Bytes()))
	if err != nil || config.Width != 48 || config.Height != 36 || preview.Body.Len() >= full.Body.Len() {
		t.Fatalf("preview is %dx%d, %d bytes vs %d bytes: %v", config.Width, config.Height, preview.Body.Len(), full.Body.Len(), err)
	}
	if preview.Header().Get("ETag") == full.Header().Get("ETag") {
		t.Fatal("the two representations shared a cache validator")
	}
	var album struct{ Photos []photoEntry }
	if err := json.Unmarshal(get("/api/v1/photos").Body.Bytes(), &album); err != nil || len(album.Photos) != 1 {
		t.Fatalf("album listing = %+v, %v", album, err)
	}
	if !bytes.Equal(album.Photos[0].PreviewData, preview.Body.Bytes()) || album.Photos[0].PreviewURL != thumbnail+"&size=preview" {
		t.Fatal("album listing did not include the cached preview")
	}
}

func TestAlbumListingNoticesChanges(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := root.Mkdir("trip", 0755); err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile("trip/a.jpg", []byte("a"), 0600); err != nil {
		t.Fatal(err)
	}
	handler := (&manager{root: root}).routes(fstest.MapFS{})
	names := func() []string {
		t.Helper()
		reply := httptest.NewRecorder()
		handler.ServeHTTP(reply, httptest.NewRequest("GET", "/api/v1/photos", nil))
		var album struct{ Photos []photoEntry }
		if err := json.Unmarshal(reply.Body.Bytes(), &album); err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, photo := range album.Photos {
			names = append(names, photo.Path)
		}
		return names
	}
	if got := strings.Join(names(), ","); got != "trip/a.jpg" {
		t.Fatalf("album = %s", got)
	}
	// A file copied in outside the manager changes its directory's modification time.
	if err := root.WriteFile("trip/b.jpg", []byte("b"), 0600); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(time.Hour)
	if err := root.Chtimes("trip", future, future); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(names(), ","); got != "trip/a.jpg,trip/b.jpg" {
		t.Fatalf("album after external copy = %s", got)
	}
	reply := httptest.NewRecorder()
	handler.ServeHTTP(reply, httptest.NewRequest("PATCH", "/api/v1/photos/file?path=trip/a.jpg", strings.NewReader(`{"name":"c.jpg"}`)))
	if reply.Code != http.StatusNoContent {
		t.Fatalf("rename = %d: %s", reply.Code, reply.Body.String())
	}
	// Restoring the old directory time proves the manager's own moves invalidate the cache.
	if err := root.Chtimes("trip", future, future); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(names(), ","); got != "trip/b.jpg,trip/c.jpg" {
		t.Fatalf("album after rename = %s", got)
	}
}
