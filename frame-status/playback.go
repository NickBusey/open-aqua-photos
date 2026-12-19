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

type playbackView struct {
	CanWake      bool   `json:"canWake,omitempty"`
	Available    bool   `json:"available"`
	Paused       bool   `json:"paused"`
	Path         string `json:"path,omitempty"`
	Asleep       bool   `json:"asleep,omitempty"`
	Night        bool   `json:"night,omitempty"`
	ScreenWidth  int    `json:"screenWidth,omitempty"`
	ScreenHeight int    `json:"screenHeight,omitempty"`
	PhotoWidth   int    `json:"photoWidth,omitempty"`
	PhotoHeight  int    `json:"photoHeight,omitempty"`
	Fill         bool   `json:"fill,omitempty"`
}

// Playback reads the current photo and playback controls from a frame.
func (s *FrameService) Playback(ctx context.Context, host string) (playbackView, error) {
	frame, err := s.findFrame(host)
	if err != nil {
		return playbackView{}, err
	}
	// Poll the working address first so the Wake button reflects screen changes
	// without waiting for the unreachable address on every refresh.
	if active, ok := s.playbackURLs.Load(host); ok && active == frame.APIFallbackURL && frame.APIFallbackURL != "" {
		frame.APIURL, frame.APIFallbackURL = frame.APIFallbackURL, frame.APIURL
	}
	reply, err := fetchFrameMedia(ctx, frame, "playback", nil, "", 32<<10)
	if reply.code == http.StatusNotFound {
		return playbackView{}, nil
	}
	if err != nil {
		return playbackView{}, err
	}
	// Remember whichever address answered, even with the slideshow closed, so a
	// fallback that stops working is not tried first on every later poll.
	s.playbackURLs.Store(host, reply.url)
	var view playbackView
	if err := json.Unmarshal(reply.body, &view); err != nil {
		return view, err
	}
	return view, nil
}

// ControlPlayback sends one action to the last reachable playback API.
func (s *FrameService) ControlPlayback(ctx context.Context, host, action string) error {
	switch action {
	case "previous", "next", "pause", "play", "wake":
	default:
		return fmt.Errorf("invalid playback action")
	}
	frame, err := s.findFrame(host)
	if err != nil {
		return err
	}
	if active, ok := s.playbackURLs.Load(host); ok && active == frame.APIFallbackURL && frame.APIFallbackURL != "" {
		frame.APIURL = frame.APIFallbackURL
	}
	body, _ := json.Marshal(map[string]string{"action": action})
	reply, err := requestFrameAPI(ctx, frame, http.MethodPost, "playback", nil, "", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer reply.Body.Close()
	if reply.StatusCode != http.StatusNoContent {
		message, _ := io.ReadAll(io.LimitReader(reply.Body, 1024))
		return fmt.Errorf("%s", strings.TrimSpace(string(message)))
	}
	return nil
}
