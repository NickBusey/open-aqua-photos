package main

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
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
	Asleep   bool          `json:"asleep"`
	Night    bool          `json:"night"`
	Settings frameSettings `json:"settings"`
	frameRendering
}

type playbackView struct {
	CanWake   bool   `json:"canWake,omitempty"`
	Available bool   `json:"available"`
	Paused    bool   `json:"paused"`
	Path      string `json:"path,omitempty"`
	Asleep    bool   `json:"asleep,omitempty"`
	Night     bool   `json:"night,omitempty"`
	frameRendering
}

type framePlayback struct {
	stateFile  string
	controls   sync.Mutex
	foreground sync.Mutex
	checkedAt  time.Time
	active     bool
}

// Status polls from every open client share one dumpsys run within this window.
const foregroundCacheAge = 5 * time.Second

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
		switch entry.Name {
		case "home_assistant_dashboard":
			state.Settings.DashboardURL = entry.Value
			continue
		case "home_assistant_entities":
			state.Settings.DashboardEntities = entry.Value
			continue
		case "home_assistant_token":
			state.Settings.DashboardTokenSaved = entry.Value != ""
			continue
		case "weather_location":
			if validDisplayText(entry.Value, 100) {
				state.Settings.WeatherLocation = entry.Value
			}
			continue
		case "mqtt_username":
			if validDisplayText(entry.Value, 100) {
				state.Settings.MQTTUsername = entry.Value
			}
			continue
		case "mqtt_host":
			if validBrokerHost(entry.Value) {
				state.Settings.MQTTHost = entry.Value
			}
			continue
		case "mqtt_password":
			if validDisplayText(entry.Value, 200) {
				state.Settings.MQTTPassword = entry.Value
			}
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
		case "schedule":
			state.Settings.ScheduleEnabled = entry.Value
		case "mqtt_enabled":
			state.Settings.MQTTEnabled = entry.Value
		case "screen_asleep":
			state.Asleep = entry.Value
		case "night_mode":
			state.Night = entry.Value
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
		case "schedule_off":
			if entry.Value < 24*60 {
				state.Settings.ScheduleOff = scheduleTime(entry.Value)
			}
		case "schedule_on":
			if entry.Value < 24*60 {
				state.Settings.ScheduleOn = scheduleTime(entry.Value)
			}
		case "dim_percent":
			state.Settings.DimPercent = min(100, max(8, entry.Value))
		case "mqtt_port":
			if entry.Value >= 1 && entry.Value <= 65535 {
				state.Settings.MQTTPort = entry.Value
			}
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

func (p *framePlayback) playerForeground(ctx context.Context, maxAge time.Duration) (bool, error) {
	p.foreground.Lock()
	defer p.foreground.Unlock()
	if !p.checkedAt.IsZero() && time.Since(p.checkedAt) < maxAge {
		return p.active, nil
	}
	active, err := framePlayerForeground(ctx)
	if err != nil {
		p.checkedAt = time.Time{}
		return false, err
	}
	p.checkedAt, p.active = time.Now(), active
	return active, nil
}

func (m *manager) playbackView(ctx context.Context, maxAge time.Duration) (playbackView, error) {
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
	if state.Current == "" && !state.Asleep {
		return view, nil
	}
	active, err := m.playback.playerForeground(ctx, maxAge)
	if err != nil || !active {
		return view, err
	}
	view.Asleep, view.Night, view.CanWake = state.Asleep, state.Night, state.Asleep
	if state.Current == "" {
		return view, nil
	}
	view.Available, view.Paused = true, state.Paused
	if relative, err := filepath.Rel(m.root.Name(), state.Current); err == nil && validPhoto(relative) {
		view.Path = relative
	}
	return view, nil
}

func (m *manager) readPlayback(w http.ResponseWriter, r *http.Request) {
	state, err := m.playbackView(r.Context(), foregroundCacheAge)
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
	case "previous", "next", "pause", "play", "wake":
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
	state, err := m.playbackView(ctx, 0)
	if err != nil || (!state.Available && !(body.Action == "wake" && state.CanWake)) {
		http.Error(w, "Open Aqua Photos on the frame to control the slideshow", http.StatusConflict)
		return
	}
	if body.Action == "wake" {
		// Wake through Aqua Photos so a stale click cannot hit a photo or change playback.
		if state.CanWake {
			if failure := playerBroadcast(ctx, controlAction, "screen", "on"); failure != nil {
				http.Error(w, failure.message, failure.status)
				return
			}
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	// Send commands to Aqua Photos rather than tapping the screen: a tap or swipe
	// would reach whatever covers the photo, such as the Home Assistant dashboard or sleep cover.
	if failure := playerBroadcast(ctx, controlAction, "playback", body.Action); failure != nil {
		http.Error(w, failure.message, failure.status)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
