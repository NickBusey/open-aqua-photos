package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Settings returns the frame's current slideshow preferences.
func (s *FrameService) Settings(ctx context.Context, host string) (json.RawMessage, error) {
	frame, err := s.findFrame(host)
	if err != nil {
		return nil, err
	}
	reply, err := fetchFrameMedia(ctx, frame, "settings", nil, "", 16<<10)
	if reply.code == http.StatusNotFound {
		return nil, fmt.Errorf("update the frame manager to view its settings")
	}
	if err != nil {
		return nil, err
	}
	if !json.Valid(reply.body) {
		return nil, fmt.Errorf("the frame did not return valid slideshow settings")
	}
	s.settingsURLs.Store(host, reply.url)
	return json.RawMessage(reply.body), nil
}

// UpdateSettings saves the complete settings on the endpoint used to read them.
func (s *FrameService) UpdateSettings(ctx context.Context, host string, settings json.RawMessage) error {
	frame, err := s.findFrame(host)
	if err != nil {
		return err
	}
	if active, ok := s.settingsURLs.Load(host); ok && active == frame.APIFallbackURL && frame.APIFallbackURL != "" {
		frame.APIURL = frame.APIFallbackURL
	}
	reply, err := requestFrameAPI(ctx, frame, http.MethodPut, "settings", nil, "", bytes.NewReader(settings))
	if err != nil {
		return err
	}
	defer reply.Body.Close()
	if reply.StatusCode == http.StatusMethodNotAllowed {
		return fmt.Errorf("update the frame manager to edit its settings")
	}
	if reply.StatusCode != http.StatusOK {
		message, _ := io.ReadAll(io.LimitReader(reply.Body, 1024))
		if detail := strings.TrimSpace(string(message)); detail != "" {
			return fmt.Errorf("%s", detail)
		}
		return fmt.Errorf("frame settings API returned %s", reply.Status)
	}
	return nil
}
