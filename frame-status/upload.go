package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	uploadLimit        = 64 << 20
	uploadProbeTimeout = 18 * time.Second
)

type uploadSelection struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	HasMotion bool   `json:"hasMotion"`
	path      string
	motion    string
}

type uploadResult struct {
	Sent   int      `json:"sent"`
	Errors []string `json:"errors"`
}

// ChoosePhotos only makes files explicitly selected in the native picker available for upload.
func (s *FrameService) ChoosePhotos() ([]uploadSelection, error) {
	paths, err := application.Get().Dialog.OpenFile().
		SetTitle("Choose photos to send").
		CanChooseFiles(true).
		CanChooseDirectories(false).
		AddFilter("Photos and motion clips", "*.jpg;*.jpeg;*.png;*.webp;*.mov;*.mp4").
		PromptForMultipleSelection()
	if err != nil || len(paths) == 0 {
		return nil, err
	}
	batch, err := prepareUpload(paths)
	if err != nil {
		return nil, err
	}
	selected := make(map[string]uploadSelection, len(batch))
	for _, photo := range batch {
		selected[photo.ID] = photo
	}
	s.uploadMu.Lock()
	s.uploads = selected
	s.uploadMu.Unlock()
	return batch, nil
}

func prepareUpload(paths []string) ([]uploadSelection, error) {
	var selected []uploadSelection
	var clips []string
	names := make(map[string]bool, len(paths))
	for _, path := range paths {
		name := filepath.Base(path)
		switch strings.ToLower(filepath.Ext(name)) {
		case ".mov", ".mp4":
			clips = append(clips, path)
		case ".jpg", ".jpeg", ".png", ".webp":
			key := strings.ToLower(name)
			if names[key] {
				return nil, fmt.Errorf("select one file named %s", name)
			}
			names[key] = true
			selected = append(selected, uploadSelection{ID: rand.Text(), Name: name, path: path})
		default:
			return nil, fmt.Errorf("%s has an unsupported photo format", name)
		}
	}
	for _, clip := range clips {
		base := strings.TrimSuffix(clip, filepath.Ext(clip))
		match := -1
		for i, photo := range selected {
			if strings.EqualFold(strings.TrimSuffix(photo.path, filepath.Ext(photo.path)), base) {
				if match != -1 {
					return nil, fmt.Errorf("select one matching photo for %s", filepath.Base(clip))
				}
				match = i
			}
		}
		if match == -1 {
			return nil, fmt.Errorf("select the matching still photo with %s", filepath.Base(clip))
		}
		if selected[match].HasMotion {
			return nil, fmt.Errorf("select one motion clip for %s", selected[match].Name)
		}
		selected[match].HasMotion = true
		selected[match].motion = clip
	}
	return selected, nil
}

// UploadPhotos sends a picked batch to a single frame so callers can track each destination separately.
func (s *FrameService) UploadPhotos(ctx context.Context, host string, ids []string, uploader string) (uploadResult, error) {
	frame, err := s.findFrame(host)
	if err != nil {
		return uploadResult{}, err
	}
	if frame.APIURL == "" || len(ids) == 0 {
		return uploadResult{}, fmt.Errorf("choose photos and a frame with a configured manager")
	}
	batch := make([]uploadSelection, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	s.uploadMu.Lock()
	for _, id := range ids {
		if selected, ok := s.uploads[id]; ok && !seen[id] {
			batch = append(batch, selected)
			seen[id] = true
		}
	}
	s.uploadMu.Unlock()
	if len(batch) != len(ids) {
		return uploadResult{}, fmt.Errorf("the photo selection changed. Choose the files again")
	}

	check, cancel := context.WithTimeout(ctx, uploadProbeTimeout)
	status := apiStatus(check, frame)
	cancel()
	if status.Error != "" {
		return uploadResult{}, fmt.Errorf("%s", status.Error)
	}
	frame.APIURL = status.ManagerURL
	result := uploadResult{Errors: []string{}}
	uploader = strings.TrimSpace(uploader)
	for _, photo := range batch {
		query := url.Values{"path": {photo.Name}}
		if uploader != "" {
			query.Set("uploader", uploader)
		}
		if err := sendPhotoFile(ctx, frame, "photos/file", query, photo.path); err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", photo.Name, err))
			continue
		}
		result.Sent++
		if photo.HasMotion {
			query.Del("uploader")
			query.Set("extension", strings.ToLower(filepath.Ext(photo.motion)))
			if err := sendPhotoFile(ctx, frame, "photos/motion", query, photo.motion); err != nil {
				result.Errors = append(result.Errors, fmt.Sprintf("%s: still uploaded. Motion clip: %v", photo.Name, err))
			}
		}
	}
	return result, nil
}

func sendPhotoFile(ctx context.Context, frame Frame, endpoint string, query url.Values, filename string) error {
	file, err := os.Open(filename)
	if err != nil {
		return fmt.Errorf("could not open the selected file")
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil || !stat.Mode().IsRegular() {
		return fmt.Errorf("the selected file is no longer available")
	}
	if stat.Size() > uploadLimit {
		return fmt.Errorf("the file exceeds the 64 MiB upload limit")
	}
	response, err := requestFrameAPI(ctx, frame, http.MethodPut, endpoint, query, "", file)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 1024))
		if message := strings.TrimSpace(string(body)); message != "" {
			return fmt.Errorf("%s", message)
		}
		return fmt.Errorf("the frame returned %s", response.Status)
	}
	return nil
}
