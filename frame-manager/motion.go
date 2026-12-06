package main

import (
	"encoding/binary"
	"errors"
	"io/fs"
	"net/http"
)

var motionExtensions = [...]string{".mov", ".mp4"}

func (m *manager) motionExtension(photo string) (string, error) {
	for _, ext := range motionExtensions {
		info, err := m.root.Lstat(photo + ext)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if info.Mode().IsRegular() {
			return ext, nil
		}
	}
	return "", nil
}

func (m *manager) uploadMotion(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("path")
	ext := r.URL.Query().Get("extension")
	if !validPhoto(name) || (ext != ".mov" && ext != ".mp4") {
		http.Error(w, "Choose a MOV or MP4 clip for an existing photo.", http.StatusBadRequest)
		return
	}
	m.photo.Lock()
	defer m.photo.Unlock()
	info, err := m.root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() {
		http.Error(w, "Upload the matching photo first.", http.StatusNotFound)
		return
	}
	existing, err := m.motionExtension(name)
	if err == nil && existing != "" {
		err = fs.ErrExist
	}
	if err == nil {
		err = m.writeAlbumFile(name+ext, http.MaxBytesReader(w, r.Body, 64<<20), nil, func(header []byte) bool {
			return len(header) >= 16 && string(header[4:8]) == "ftyp" && binary.BigEndian.Uint32(header) >= 16
		})
	}

	var excess *http.MaxBytesError
	switch {
	case err == nil:
		w.WriteHeader(http.StatusCreated)
	case errors.Is(err, fs.ErrExist):
		http.Error(w, "This photo already has a motion clip.", http.StatusConflict)
	case errors.As(err, &excess):
		http.Error(w, "Motion clip exceeds the 64 MiB upload limit.", http.StatusRequestEntityTooLarge)
	case errors.Is(err, errWrongImage):
		http.Error(w, "The motion clip must be a QuickTime or MP4 video.", http.StatusBadRequest)
	default:
		http.Error(w, "Could not save the motion clip.", http.StatusInternalServerError)
	}
}
