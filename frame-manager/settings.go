package main

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type frameSettings struct {
	Folder             string `json:"folder"`
	Seconds            int    `json:"seconds"`
	Order              string `json:"order"`
	Transition         string `json:"transition"`
	Display            string `json:"display"`
	ShowClock          bool   `json:"showClock"`
	ShowInfo           bool   `json:"showInfo"`
	WeatherLocation    string `json:"weatherLocation"`
	ShowDailyForecast  bool   `json:"showDailyForecast"`
	ShowHourlyForecast bool   `json:"showHourlyForecast"`
	BrightnessMode     string `json:"brightnessMode"`
	BrightnessPercent  int    `json:"brightnessPercent"`
}

func defaultFrameSettings() frameSettings {
	// These defaults match FrameActivity on the Android frame.
	return frameSettings{
		Folder: "/storage/emulated/0/Pictures/AquaFrame", Seconds: 15,
		Order: "folder", Transition: "instant", Display: "fit",
		ShowInfo:       true,
		BrightnessMode: "system", BrightnessPercent: 70,
	}
}

const settingsAction = playerPackage + ".action.UPDATE_SETTINGS"

func (m *manager) currentSettings() (frameSettings, bool) {
	var snapshot playbackPreferences
	if m.playback == nil {
		return snapshot.Settings, false
	}
	data, err := os.ReadFile(m.playback.stateFile)
	ok := err == nil && json.Unmarshal(data, &snapshot) == nil && snapshot.Settings.Folder != ""
	return snapshot.Settings, ok
}

func (m *manager) readSettings(w http.ResponseWriter, _ *http.Request) {
	if settings, ok := m.currentSettings(); ok {
		sendJSON(w, settings)
		return
	}
	http.Error(w, "Slideshow settings are unavailable. Open Aqua Photos on the frame.", http.StatusServiceUnavailable)
}

func decodeSettings(body io.Reader, existing frameSettings) (frameSettings, bool) {
	var update struct {
		frameSettings
		ShowClock          *bool   `json:"showClock"`
		ShowInfo           *bool   `json:"showInfo"`
		WeatherLocation    *string `json:"weatherLocation"`
		ShowDailyForecast  *bool   `json:"showDailyForecast"`
		ShowHourlyForecast *bool   `json:"showHourlyForecast"`
	}
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	if decoder.Decode(&update) != nil || decoder.Decode(new(any)) != io.EOF || update.ShowClock == nil {
		return frameSettings{}, false
	}
	settings := update.frameSettings
	settings.ShowClock = *update.ShowClock
	settings.ShowInfo = existing.ShowInfo
	settings.WeatherLocation = existing.WeatherLocation
	settings.ShowDailyForecast = existing.ShowDailyForecast
	settings.ShowHourlyForecast = existing.ShowHourlyForecast
	if update.ShowInfo != nil {
		settings.ShowInfo = *update.ShowInfo
	}
	if update.WeatherLocation != nil {
		settings.WeatherLocation = strings.TrimSpace(*update.WeatherLocation)
	}
	if update.ShowDailyForecast != nil {
		settings.ShowDailyForecast = *update.ShowDailyForecast
	}
	if update.ShowHourlyForecast != nil {
		settings.ShowHourlyForecast = *update.ShowHourlyForecast
	}
	valid := filepath.IsAbs(settings.Folder) && !strings.ContainsAny(settings.Folder, "\x00\r\n") &&
		validDisplayText(settings.WeatherLocation, 100) &&
		slices.Contains([]int{5, 10, 15, 30, 60, 300, 900, 3600, 86400}, settings.Seconds) &&
		slices.Contains([]string{"folder", "newest", "shuffle"}, settings.Order) &&
		slices.Contains([]string{"instant", "fade"}, settings.Transition) &&
		slices.Contains([]string{"fit", "fill"}, settings.Display) &&
		slices.Contains([]string{"system", "manual", "ambient"}, settings.BrightnessMode) &&
		settings.BrightnessPercent >= 8 && settings.BrightnessPercent <= 100
	return settings, valid
}

func (m *manager) writeSettings(w http.ResponseWriter, r *http.Request) {
	if m.playback == nil || !m.playback.controls.TryLock() {
		http.Error(w, "Slideshow controls are busy. Try again in a moment.", http.StatusConflict)
		return
	}
	defer m.playback.controls.Unlock()
	current, ok := m.currentSettings()
	if !ok {
		current = defaultFrameSettings()
	}
	settings, valid := decodeSettings(http.MaxBytesReader(w, r.Body, 8<<10), current)
	if !valid {
		http.Error(w, "Invalid slideshow settings.", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	payload, _ := json.Marshal(settings)
	command := exec.CommandContext(ctx, "/system/bin/sh", "/system/bin/am", "broadcast",
		"--receiver-foreground", "-a", settingsAction, "-p", playerPackage, "--es", "settings", string(payload))
	command.Env = append(os.Environ(), "PATH=/system/bin:/system/xbin")
	output, err := command.CombinedOutput()
	if err != nil {
		log.Printf("send player settings: %v", err)
		http.Error(w, "Could not reach Aqua Photos on the frame.", http.StatusServiceUnavailable)
		return
	}
	result := strings.TrimSpace(string(output))
	if _, data, rejected := strings.Cut(result, "Broadcast completed: result=1, data=\""); rejected {
		http.Error(w, strings.TrimSuffix(data, "\""), http.StatusUnprocessableEntity)
		return
	}
	if !strings.HasSuffix(result, "Broadcast completed: result=-1") {
		http.Error(w, "Open the current version of Aqua Photos on the frame to edit its settings.", http.StatusServiceUnavailable)
		return
	}
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		if saved, ok := m.currentSettings(); ok && saved == settings {
			sendJSON(w, saved)
			return
		}
		select {
		case <-ctx.Done():
			http.Error(w, "Settings were sent. Reload them to confirm the frame saved them.", http.StatusGatewayTimeout)
			return
		case <-ticker.C:
		}
	}
}

func validDisplayText(value string, maximum int) bool {
	return utf8.RuneCountInString(value) <= maximum && !strings.ContainsFunc(value, unicode.IsControl)
}
