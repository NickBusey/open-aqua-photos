package main

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	playerPackage = "org.openaquaphotos.frame"
	playerPrefs   = "/data/data/" + playerPackage + "/shared_prefs/frame.xml"
)

type frameRendering struct {
	ScreenWidth  int  `json:"screenWidth,omitempty"`
	ScreenHeight int  `json:"screenHeight,omitempty"`
	PhotoWidth   int  `json:"photoWidth,omitempty"`
	PhotoHeight  int  `json:"photoHeight,omitempty"`
	Fill         bool `json:"fill,omitempty"`
}

type playbackPreferences struct {
	Current  string        `json:"current"`
	Paused   bool          `json:"paused"`
	Settings frameSettings `json:"settings"`
	frameRendering
}

type playbackView struct {
	Available bool   `json:"available"`
	Paused    bool   `json:"paused"`
	Path      string `json:"path,omitempty"`
	frameRendering
}

type framePlayback struct {
	stateFile string
	controls  sync.Mutex
}

func parsePlaybackPreferences(data []byte) (playbackPreferences, error) {
	var document struct {
		XMLName xml.Name `xml:"map"`
		Strings []struct {
			Name  string `xml:"name,attr"`
			Value string `xml:",chardata"`
		} `xml:"string"`
		Booleans []struct {
			Name  string `xml:"name,attr"`
			Value bool   `xml:"value,attr"`
		} `xml:"boolean"`
		Integers []struct {
			Name  string `xml:"name,attr"`
			Value int    `xml:"value,attr"`
		} `xml:"int"`
	}
	state := playbackPreferences{Settings: defaultFrameSettings()}
	if err := xml.Unmarshal(data, &document); err != nil {
		return state, err
	}
	for _, entry := range document.Strings {
		if entry.Name == "weather_location" && validDisplayText(entry.Value, 100) {
			state.Settings.WeatherLocation = entry.Value
			continue
		}
		if !filepath.IsAbs(entry.Value) {
			continue
		}
		switch entry.Name {
		case "current":
			state.Current = entry.Value
		case "folder":
			state.Settings.Folder = entry.Value
		}
	}
	for _, entry := range document.Booleans {
		switch entry.Name {
		case "paused":
			state.Paused = entry.Value
		case "fill":
			state.Fill = entry.Value
			if entry.Value {
				state.Settings.Display = "fill"
			}
		case "fade":
			if entry.Value {
				state.Settings.Transition = "fade"
			}
		case "show_clock":
			state.Settings.ShowClock = entry.Value
		case "show_info":
			state.Settings.ShowInfo = entry.Value
		case "show_daily_forecast":
			state.Settings.ShowDailyForecast = entry.Value
		case "show_hourly_forecast":
			state.Settings.ShowHourlyForecast = entry.Value
		}
	}
	for _, entry := range document.Integers {
		if entry.Value < 0 {
			continue
		}
		switch entry.Name {
		case "screen_width":
			state.ScreenWidth = entry.Value
		case "screen_height":
			state.ScreenHeight = entry.Value
		case "photo_width":
			state.PhotoWidth = entry.Value
		case "photo_height":
			state.PhotoHeight = entry.Value
		case "seconds":
			if entry.Value > 0 {
				state.Settings.Seconds = entry.Value
			}
		case "album_order":
			modes := [...]string{"folder", "newest", "shuffle"}
			if entry.Value < len(modes) {
				state.Settings.Order = modes[entry.Value]
			}
		case "brightness_mode":
			modes := [...]string{"system", "manual", "ambient"}
			if entry.Value < len(modes) {
				state.Settings.BrightnessMode = modes[entry.Value]
			}
		case "brightness_percent":
			state.Settings.BrightnessPercent = min(100, max(8, entry.Value))
		}
	}
	return state, nil
}

// The supervisor publishes only the slideshow state. HTTP requests and input
// events continue to run with Android's unprivileged shell identity.
func publishPlayback(ctx context.Context, destination string) {
	var previous *playbackPreferences
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		data, err := os.ReadFile(playerPrefs)
		if err == nil {
			state, err := parsePlaybackPreferences(data)
			if err == nil && (previous == nil || *previous != state) {
				if writePlaybackSnapshot(destination, state) == nil {
					previous = &state
				}
			}
		} else if errors.Is(err, os.ErrNotExist) {
			_ = os.Remove(destination)
			previous = nil
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func writePlaybackSnapshot(destination string, state playbackPreferences) error {
	local, err := os.CreateTemp(filepath.Dir(destination), ".playback-*")
	if err != nil {
		return err
	}
	defer os.Remove(local.Name())
	if err = json.NewEncoder(local).Encode(state); err == nil {
		err = local.Chown(0, 2000)
	}
	if err == nil {
		err = local.Chmod(0640)
	}
	if closeErr := local.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(local.Name(), destination)
}

func framePlayerForeground(ctx context.Context) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, "/system/bin/dumpsys", "activity", "activities").Output()
	if err != nil {
		return false, err
	}
	for line := range strings.SplitSeq(string(output), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "mResumedActivity:") {
			return strings.Contains(line, " "+playerPackage+"/"), nil
		}
	}
	return false, nil
}

func (m *manager) playbackView(ctx context.Context) (playbackView, error) {
	if m.playback == nil {
		return playbackView{}, nil
	}
	data, err := os.ReadFile(m.playback.stateFile)
	if errors.Is(err, os.ErrNotExist) {
		return playbackView{}, nil
	}
	if err != nil {
		return playbackView{}, err
	}
	var state playbackPreferences
	if err := json.Unmarshal(data, &state); err != nil {
		return playbackView{}, err
	}
	view := playbackView{frameRendering: state.frameRendering}
	if state.Current == "" {
		return view, nil
	}
	active, err := framePlayerForeground(ctx)
	if err != nil || !active {
		return view, err
	}
	view.Available, view.Paused = true, state.Paused
	if relative, err := filepath.Rel(m.root.Name(), state.Current); err == nil && validPhoto(relative) {
		view.Path = relative
	}
	return view, nil
}

func (m *manager) readPlayback(w http.ResponseWriter, r *http.Request) {
	state, err := m.playbackView(r.Context())
	if err != nil {
		http.Error(w, "Could not read the frame slideshow", http.StatusServiceUnavailable)
		return
	}
	sendJSON(w, state)
}

func (m *manager) controlPlayback(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action string `json:"action"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512)).Decode(&body); err != nil {
		http.Error(w, "Invalid playback action", http.StatusBadRequest)
		return
	}
	switch body.Action {
	case "previous", "next", "pause", "play":
	default:
		http.Error(w, "Invalid playback action", http.StatusBadRequest)
		return
	}
	if m.playback == nil || !m.playback.controls.TryLock() {
		http.Error(w, "Slideshow controls unavailable", http.StatusConflict)
		return
	}
	defer m.playback.controls.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 22*time.Second)
	defer cancel()
	state, err := m.playbackView(ctx)
	if err != nil || !state.Available {
		http.Error(w, "Open Aqua Photos on the frame to control the slideshow", http.StatusConflict)
		return
	}
	if err := applyPlaybackAction(ctx, body.Action); err != nil {
		log.Printf("playback %s: %v", body.Action, err)
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type playerNode struct {
	Package string       `xml:"package,attr"`
	Label   string       `xml:"text,attr"`
	Desc    string       `xml:"content-desc,attr"`
	Bounds  string       `xml:"bounds,attr"`
	Nodes   []playerNode `xml:"node"`
}

type playerBounds struct{ left, top, right, bottom int }

func (node playerNode) find(label string) (playerBounds, bool) {
	if node.Package == playerPackage && (node.Label == label || node.Desc == label) {
		var b playerBounds
		if _, err := fmt.Sscanf(node.Bounds, "[%d,%d][%d,%d]", &b.left, &b.top, &b.right, &b.bottom); err == nil && b.right > b.left && b.bottom > b.top {
			return b, true
		}
	}
	for _, child := range node.Nodes {
		if bounds, ok := child.find(label); ok {
			return bounds, true
		}
	}
	return playerBounds{}, false
}

func readPlayerWindow(ctx context.Context) (playerNode, error) {
	var hierarchy playerNode
	dir, err := os.MkdirTemp("/data/local/tmp", "aqua-ui-")
	if err != nil {
		return hierarchy, err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "window.xml")
	command := exec.CommandContext(ctx, "/system/bin/sh", "/system/bin/uiautomator", "dump", "--compressed", file)
	command.Dir = "/data/local/tmp"
	command.Env = append(os.Environ(), "PATH=/system/bin:/system/xbin", "HOME=/data/local/tmp", "USER=shell")
	output, err := command.CombinedOutput()
	if err != nil {
		return hierarchy, fmt.Errorf("uiautomator: %w: %.300s", err, strings.TrimSpace(string(output)))
	}
	data, err := os.ReadFile(file)
	if err == nil {
		err = xml.Unmarshal(data, &hierarchy)
	}
	if err != nil {
		return hierarchy, fmt.Errorf("read UI hierarchy: %w: %.300s", err, strings.TrimSpace(string(output)))
	}
	return hierarchy, err
}

func playerInput(ctx context.Context, gesture string, coordinates ...int) error {
	args := []string{"/system/bin/input", gesture}
	for _, position := range coordinates {
		args = append(args, strconv.Itoa(position))
	}
	command := exec.CommandContext(ctx, "/system/bin/sh", args...)
	command.Env = append(os.Environ(), "PATH=/system/bin:/system/xbin")
	output, err := command.CombinedOutput()
	if err != nil {
		return fmt.Errorf("send slideshow input: %w: %.300s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

func (b playerBounds) tap(ctx context.Context) error {
	return playerInput(ctx, "tap", (b.left+b.right)/2, (b.top+b.bottom)/2)
}

func applyPlaybackAction(ctx context.Context, action string) error {
	window, err := readPlayerWindow(ctx)
	if err != nil {
		log.Printf("read slideshow controls: %v", err)
		return errors.New("could not read the slideshow controls")
	}
	photo, visible := window.find("Current photo")
	if !visible {
		return fmt.Errorf("the frame is not showing a photo")
	}
	if action == "previous" || action == "next" {
		width, y := photo.right-photo.left, (photo.top+photo.bottom)/2
		left, right := photo.left+width/4, photo.right-width/4
		if action == "next" {
			left, right = right, left
		}
		return playerInput(ctx, "swipe", left, y, right, y, 260)
	}
	play, canPlay := window.find("Play")
	pause, canPause := window.find("Pause")
	if !canPlay && !canPause {
		if err := photo.tap(ctx); err != nil {
			return fmt.Errorf("could not open the slideshow controls")
		}
		window, err = readPlayerWindow(ctx)
		if err != nil {
			log.Printf("read open slideshow controls: %v", err)
			return errors.New("could not read the slideshow controls")
		}
		play, canPlay = window.find("Play")
		pause, canPause = window.find("Pause")
		if canPlay || canPause {
			defer func() {
				if foreground, _ := framePlayerForeground(ctx); foreground {
					_ = photo.tap(ctx)
				}
			}()
		}
	}
	if action == "play" && canPlay {
		return play.tap(ctx)
	}
	if action == "pause" && canPause {
		return pause.tap(ctx)
	}
	if canPlay || canPause {
		return nil // Already in the requested state.
	}
	return fmt.Errorf("could not find the slideshow’s play or pause control")
}
