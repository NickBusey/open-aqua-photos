package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
)

const trashFolder = ".aqua-trash"

type manager struct {
	root     *os.Root
	name     string
	photo    sync.Mutex
	thumbs   *thumbnailCache
	build    buildDetails
	playback *framePlayback
	listing  sync.Mutex
	listings map[string]*albumListing
	albumGen atomic.Uint64
}

// albumListing caches a sorted album walk. It stays valid while the manager has not moved any
// photo and no album directory has changed, which also catches files added outside the manager.
type albumListing struct {
	photos     []photoEntry
	dirs       map[string]time.Time
	generation uint64
}

type photoEntry struct {
	Path         string `json:"path"`
	Name         string `json:"name"`
	Size         int64  `json:"size"`
	ThumbnailURL string `json:"thumbnailUrl"`
	PreviewURL   string `json:"previewUrl,omitempty"`
	PreviewData  []byte `json:"previewData,omitempty"`
	previewStamp [sha256.Size]byte
}

func (m *manager) routes(ui fs.FS) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/status", m.status)
	mux.HandleFunc("GET /api/v1/playback", m.readPlayback)
	mux.HandleFunc("POST /api/v1/playback", m.controlPlayback)
	mux.HandleFunc("GET /api/v1/settings", m.readSettings)
	mux.HandleFunc("PUT /api/v1/settings", m.writeSettings)
	mux.HandleFunc("GET /api/v1/photos", m.list)
	mux.HandleFunc("GET /api/v1/photos/thumbnail", m.thumbnail)
	mux.HandleFunc("GET /api/v1/photos/file", m.stream)
	mux.HandleFunc("PUT /api/v1/photos/file", m.upload)
	mux.HandleFunc("PUT /api/v1/photos/motion", m.uploadMotion)
	mux.HandleFunc("PATCH /api/v1/photos/file", m.rename)
	mux.HandleFunc("DELETE /api/v1/photos/file", m.trash)
	mux.HandleFunc("POST /api/v1/photos/restore", m.restore)
	mux.Handle("/api/", http.NotFoundHandler())
	mux.Handle("/", http.FileServerFS(ui))
	return mux
}

func sendJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(value)
}

func photoType(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	default:
		return ""
	}
}

func validPhoto(name string) bool {
	if photoType(name) == "" || len(name) > 2048 {
		return false
	}
	for _, component := range strings.Split(name, "/") {
		if component == "" || strings.HasPrefix(component, ".") ||
			strings.Contains(component, "\\") || strings.ContainsFunc(component, unicode.IsControl) {
			return false
		}
	}
	return true
}

func (m *manager) list(w http.ResponseWriter, r *http.Request) {
	trash := r.URL.Query().Get("trash") == "1"
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 50
	}
	limit = min(100, limit)
	photos, err := m.albumPhotos(trash)
	if err != nil {
		http.Error(w, "Could not read the photo album: "+err.Error(), http.StatusInternalServerError)
		return
	}
	offset = min(max(0, offset), len(photos))
	page := slices.Clone(photos[offset:min(len(photos), offset+limit)])
	if m.thumbs != nil {
		for i := range page {
			entry := &page[i]
			location := photoLocation(r, entry.Path)
			entry.PreviewData = readThumbnail(m.thumbs.filename(location)+".preview", entry.previewStamp, maxPreviewSize)
		}
	}
	sendJSON(w, struct {
		Photos []photoEntry `json:"photos"`
		Total  int          `json:"total"`
	}{page, len(photos)})
}

// invalidateAlbum drops cached listings after the manager adds, moves, or removes a photo.
func (m *manager) invalidateAlbum() {
	m.albumGen.Add(1)
}

func (m *manager) albumPhotos(trash bool) ([]photoEntry, error) {
	base := "."
	if trash {
		base = trashFolder
	}
	m.listing.Lock()
	defer m.listing.Unlock()
	generation := m.albumGen.Load()
	if cached := m.listings[base]; cached != nil && cached.generation == generation && m.unchangedDirs(cached.dirs) {
		return cached.photos, nil
	}
	listing := &albumListing{photos: []photoEntry{}, dirs: map[string]time.Time{}, generation: generation}
	err := fs.WalkDir(m.root.FS(), base, func(location string, entry fs.DirEntry, err error) error {
		if trash && location == base && errors.Is(err, fs.ErrNotExist) {
			listing = nil
			return nil
		}
		if err != nil {
			return err
		}
		if location != base && strings.HasPrefix(entry.Name(), ".") {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			// WalkDir reports a directory before reading it, so later changes alter this time.
			info, err := entry.Info()
			if err != nil {
				return err
			}
			listing.dirs[location] = info.ModTime()
			return nil
		}
		name := strings.TrimPrefix(location, trashFolder+"/")
		if !entry.Type().IsRegular() || !validPhoto(name) {
			return nil
		}
		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		display := name
		if trash {
			_, display, _ = strings.Cut(name, "/")
		}
		query := url.Values{"path": {name}}
		if trash {
			query.Set("trash", "1")
		}
		photo := photoEntry{
			Path: name, Name: display, Size: info.Size(),
			ThumbnailURL: "/api/v1/photos/thumbnail?" + query.Encode(),
		}
		if m.thumbs != nil {
			photo.PreviewURL = photo.ThumbnailURL + "&size=preview"
			photo.previewStamp = previewVersion(thumbnailVersion(info))
		}
		listing.photos = append(listing.photos, photo)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if listing == nil {
		// Trash has not been created yet; listing it again is free.
		delete(m.listings, base)
		return []photoEntry{}, nil
	}
	slices.SortFunc(listing.photos, func(a, b photoEntry) int { return strings.Compare(a.Name, b.Name) })
	if m.listings == nil {
		m.listings = make(map[string]*albumListing)
	}
	m.listings[base] = listing
	return listing.photos, nil
}

func (m *manager) unchangedDirs(dirs map[string]time.Time) bool {
	for dir, modified := range dirs {
		info, err := m.root.Stat(dir)
		if err != nil || !info.ModTime().Equal(modified) {
			return false
		}
	}
	return true
}

func (m *manager) stream(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("path")
	if !validPhoto(name) {
		http.Error(w, "Invalid photo path", http.StatusBadRequest)
		return
	}
	file, info, err := m.openPhoto(photoLocation(r, name))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	w.Header().Set("Content-Type", photoType(name))
	w.Header().Set("Cache-Control", "private, no-cache")
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(name)}))
	}
	http.ServeContent(w, r, path.Base(name), info.ModTime(), file)
}

func photoLocation(r *http.Request, name string) string {
	if r.URL.Query().Get("trash") == "1" {
		return path.Join(trashFolder, name)
	}
	return name
}

func (m *manager) openPhoto(location string) (*os.File, fs.FileInfo, error) {
	file, err := m.root.Open(location)
	if err != nil {
		return nil, nil, err
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		file.Close()
		return nil, nil, fs.ErrNotExist
	}
	return file, info, nil
}

func (m *manager) upload(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("path")
	uploader := strings.TrimSpace(r.URL.Query().Get("uploader"))
	if !validPhoto(name) {
		http.Error(w, "Choose a JPEG, PNG, or WebP photo", http.StatusBadRequest)
		return
	}
	if !validDisplayText(uploader, 80) {
		http.Error(w, "Enter an uploader name of up to 80 characters.", http.StatusBadRequest)
		return
	}
	m.photo.Lock()
	defer m.photo.Unlock()
	if err := m.writeAlbumFile(name, http.MaxBytesReader(w, r.Body, 64<<20), &uploader, func(header []byte) bool {
		return http.DetectContentType(header) == photoType(name)
	}); err != nil {
		var excess *http.MaxBytesError
		switch {
		case errors.Is(err, fs.ErrExist):
			http.Error(w, "A photo with that name already exists", http.StatusConflict)
		case errors.As(err, &excess):
			http.Error(w, "Photo exceeds the 64 MiB upload limit", http.StatusRequestEntityTooLarge)
		case errors.Is(err, errWrongImage):
			http.Error(w, err.Error(), http.StatusBadRequest)
		default:
			http.Error(w, "Could not save the photo: "+err.Error(), http.StatusInternalServerError)
		}
		return
	}
	w.WriteHeader(http.StatusCreated)
}

var errWrongImage = errors.New("The file does not match its image extension")

// writeAlbumFile stages a new album file and moves it into place. Photos pass an uploader (possibly
// empty) to record in their photo info; companion files such as motion clips pass nil.
func (m *manager) writeAlbumFile(name string, body io.Reader, uploader *string, matches func([]byte) bool) error {
	if _, err := m.root.Lstat(name); !errors.Is(err, fs.ErrNotExist) {
		if err == nil {
			return fs.ErrExist
		}
		return err
	}
	var header [512]byte
	n, err := io.ReadFull(body, header[:])
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return err
	}
	if !matches(header[:n]) {
		return errWrongImage
	}
	directory := path.Dir(name)
	if err := m.root.MkdirAll(directory, 0755); err != nil {
		return err
	}
	tmp := path.Join(directory, ".aqua-upload-"+rand.Text())
	file, err := m.root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	defer m.root.Remove(tmp)
	if _, err = file.Write(header[:n]); err == nil {
		_, err = io.Copy(file, body)
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if uploader != nil {
		if err := m.recordUploader(tmp, name, *uploader); err != nil {
			return err
		}
	}
	if err := m.movePhoto(tmp, name); err != nil {
		if uploader != nil && *uploader != "" {
			return errors.Join(err, m.root.Remove(photoInfoPath(name)))
		}
		return err
	}
	return nil
}

func (m *manager) rename(w http.ResponseWriter, r *http.Request) {
	from := r.URL.Query().Get("path")
	var update struct {
		Name string `json:"name"`
	}
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&update)
	if err != nil || !validPhoto(from) || !validPhoto(update.Name) || strings.Contains(update.Name, "/") ||
		photoType(from) != photoType(update.Name) {
		http.Error(w, "Enter a filename with the same image format", http.StatusBadRequest)
		return
	}
	to := path.Join(path.Dir(from), update.Name)
	m.moveResponse(w, from, to)
}

func (m *manager) trash(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("path")
	if !validPhoto(name) {
		http.Error(w, "Invalid photo path", http.StatusBadRequest)
		return
	}
	m.moveResponse(w, name, path.Join(trashFolder, rand.Text(), name))
}

func (m *manager) restore(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("path")
	_, original, ok := strings.Cut(name, "/")
	if !ok || !validPhoto(name) || !validPhoto(original) {
		http.Error(w, "Invalid Trash path", http.StatusBadRequest)
		return
	}
	m.moveResponse(w, path.Join(trashFolder, name), original)
}

func (m *manager) moveResponse(w http.ResponseWriter, from, to string) {
	m.photo.Lock()
	defer m.photo.Unlock()
	if err := m.movePhotoWithCompanions(from, to); err != nil {
		switch {
		case errors.Is(err, fs.ErrExist):
			http.Error(w, "A photo with that name already exists", http.StatusConflict)
		case errors.Is(err, fs.ErrNotExist):
			http.Error(w, "Photo no longer exists", http.StatusNotFound)
		default:
			http.Error(w, fmt.Sprintf("Could not move the photo: %v", err), http.StatusInternalServerError)
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (m *manager) movePhoto(from, to string) error {
	info, err := m.root.Lstat(from)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fs.ErrNotExist
	}
	if from == to {
		return nil
	}
	if _, err := m.root.Lstat(to); !errors.Is(err, fs.ErrNotExist) {
		if err == nil {
			return fs.ErrExist
		}
		return err
	}
	if err := m.root.MkdirAll(path.Dir(to), 0755); err != nil {
		return err
	}
	if err := m.root.Rename(from, to); err != nil {
		return err
	}
	m.invalidateAlbum()
	if m.thumbs != nil {
		m.thumbs.remove(to)
		if !strings.HasPrefix(path.Base(from), ".aqua-upload-") {
			m.thumbs.remove(from)
		}
	}
	return nil
}
