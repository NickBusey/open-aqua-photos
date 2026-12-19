package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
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
	ScheduleEnabled    bool   `json:"scheduleEnabled"`
	ScheduleOff        string `json:"scheduleOff"`
	ScheduleOn         string `json:"scheduleOn"`
	DimPercent         int    `json:"dimPercent"`
	MQTTPhoto          bool   `json:"mqttPhoto"`
	MQTTEnabled        bool   `json:"mqttEnabled"`
	MQTTHost           string `json:"mqttHost"`
	MQTTPort           int    `json:"mqttPort"`
	MQTTUsername       string `json:"mqttUsername"`
	// The broker password reaches clients only as MQTTPasswordSaved.
	MQTTPassword      string `json:"mqttPassword,omitempty"`
	MQTTPasswordSaved bool   `json:"mqttPasswordSaved,omitempty"`

	DashboardURL        string `json:"dashboardUrl"`
	DashboardEntities   string `json:"dashboardEntities"`
	DashboardToken      string `json:"dashboardToken,omitempty"`
	DashboardTokenSaved bool   `json:"dashboardTokenSaved"`
}

func defaultFrameSettings() frameSettings {
	// These defaults match FrameActivity on the Android frame.
	return frameSettings{
		Folder: "/storage/emulated/0/Pictures/AquaFrame", Seconds: 15,
		Order: "folder", Transition: "instant", Display: "fit",
		ShowInfo:       true,
		BrightnessMode: "ambient", BrightnessPercent: 70,
		ScheduleOff: "21:00", ScheduleOn: "06:00", DimPercent: 20,
		MQTTPort: 1883,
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

// publicSettings hides credentials from API responses.
func publicSettings(settings frameSettings) frameSettings {
	settings.DashboardToken = ""
	settings.MQTTPasswordSaved = settings.MQTTPassword != ""
	settings.MQTTPassword = ""
	return settings
}

// Only the manager publishes photos. Keep consent in its private, shell-writable
// directory and scope it to the chosen broker, independent of the Android APK.
func (s frameSettings) photoBroker() string {
	return net.JoinHostPort(s.MQTTHost, fmt.Sprint(s.MQTTPort))
}

func (m *manager) sharesPhoto(s frameSettings) bool {
	if m.thumbs == nil || !s.MQTTEnabled {
		return false
	}
	data, err := os.ReadFile(filepath.Join(m.thumbs.dir, "mqtt-photo"))
	return err == nil && string(data) == s.photoBroker()
}

func (m *manager) setPhotoSharing(s frameSettings) error {
	path := filepath.Join(m.thumbs.dir, "mqtt-photo")
	if s.MQTTEnabled && s.MQTTPhoto {
		return os.WriteFile(path, []byte(s.photoBroker()), 0600)
	}
	err := os.Remove(path)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func (m *manager) readSettings(w http.ResponseWriter, _ *http.Request) {
	if settings, ok := m.currentSettings(); ok {
		settings.MQTTPhoto = m.sharesPhoto(settings)
		sendJSON(w, publicSettings(settings))
		return
	}
	http.Error(w, "Slideshow settings are unavailable. Open Aqua Photos on the frame.", http.StatusServiceUnavailable)
}

var dashboardEntity = regexp.MustCompile(`^[a-z0-9_]+[.][a-z0-9_]+$`)
var dashboardToken = regexp.MustCompile(`^[a-zA-Z0-9._~-]+$`)

// Tokens are write-only. Only Android retains the secret and it never follows URL changes.
func (s *frameSettings) validateDashboard(existing frameSettings) bool {
	s.DashboardTokenSaved = false
	s.DashboardToken = strings.TrimSpace(s.DashboardToken)
	if s.DashboardURL != "" {
		u, err := url.Parse(s.DashboardURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil ||
			u.Hostname() == "" || !validBrokerHost(u.Hostname()) || strings.HasSuffix(u.Host, ":") ||
			strings.ContainsAny(s.DashboardURL, " \\") || !validDisplayText(s.DashboardURL, 1024) {
			return false
		}
		if port := u.Port(); port != "" {
			n, err := strconv.ParseUint(port, 10, 16)
			if err != nil || n == 0 {
				return false
			}
		}
		if s.DashboardEntities != "" && ((u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "") {
			return false
		}
	}
	if s.DashboardEntities == "" {
		return s.DashboardToken == ""
	}
	if s.DashboardURL == "" || len(s.DashboardToken) > 1024 {
		return false
	}
	var ids []string
	for id := range strings.SplitSeq(s.DashboardEntities, ",") {
		id = strings.TrimSpace(id)
		if !dashboardEntity.MatchString(id) {
			return false
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	s.DashboardEntities = strings.Join(ids, ",")
	if len(ids) > 24 || len(s.DashboardEntities) > 1024 {
		return false
	}
	s.DashboardTokenSaved = dashboardToken.MatchString(s.DashboardToken) ||
		(s.DashboardToken == "" && existing.DashboardTokenSaved && s.DashboardURL == existing.DashboardURL)
	return s.DashboardTokenSaved
}

func decodeSettings(body io.Reader, existing frameSettings) (frameSettings, bool) {
	var update struct {
		frameSettings
		DashboardURL       *string `json:"dashboardUrl"`
		DashboardEntities  *string `json:"dashboardEntities"`
		ShowClock          *bool   `json:"showClock"`
		ShowInfo           *bool   `json:"showInfo"`
		WeatherLocation    *string `json:"weatherLocation"`
		ShowDailyForecast  *bool   `json:"showDailyForecast"`
		ShowHourlyForecast *bool   `json:"showHourlyForecast"`
		ScheduleEnabled    *bool   `json:"scheduleEnabled"`
		ScheduleOff        *string `json:"scheduleOff"`
		ScheduleOn         *string `json:"scheduleOn"`
		DimPercent         *int    `json:"dimPercent"`
		MQTTPhoto          *bool   `json:"mqttPhoto"`
		MQTTEnabled        *bool   `json:"mqttEnabled"`
		MQTTHost           *string `json:"mqttHost"`
		MQTTPort           *int    `json:"mqttPort"`
		MQTTUsername       *string `json:"mqttUsername"`
		MQTTPassword       *string `json:"mqttPassword"`
	}
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	if decoder.Decode(&update) != nil || decoder.Decode(new(any)) != io.EOF || update.ShowClock == nil {
		return frameSettings{}, false
	}
	settings := update.frameSettings
	settings.DashboardURL, settings.DashboardEntities = existing.DashboardURL, existing.DashboardEntities
	if update.DashboardURL != nil {
		settings.DashboardURL = strings.TrimSpace(*update.DashboardURL)
	}
	if update.DashboardEntities != nil {
		settings.DashboardEntities = strings.TrimSpace(*update.DashboardEntities)
	}
	// Validate the dashboard only when this request changes it. Android may hold values
	// it accepts that these rules would not, and those must not block unrelated settings.
	if settings.DashboardURL != existing.DashboardURL || settings.DashboardEntities != existing.DashboardEntities ||
		strings.TrimSpace(settings.DashboardToken) != "" {
		if !settings.validateDashboard(existing) {
			return frameSettings{}, false
		}
	} else {
		settings.DashboardToken, settings.DashboardTokenSaved = "", existing.DashboardTokenSaved
	}
	settings.ShowClock = *update.ShowClock
	settings.ShowInfo = existing.ShowInfo
	settings.WeatherLocation = existing.WeatherLocation
	settings.ShowDailyForecast = existing.ShowDailyForecast
	settings.ShowHourlyForecast = existing.ShowHourlyForecast
	settings.ScheduleEnabled = existing.ScheduleEnabled
	settings.ScheduleOff = existing.ScheduleOff
	settings.ScheduleOn = existing.ScheduleOn
	settings.DimPercent = existing.DimPercent
	settings.MQTTEnabled = existing.MQTTEnabled
	settings.MQTTHost = existing.MQTTHost
	settings.MQTTPort = existing.MQTTPort
	settings.MQTTUsername = existing.MQTTUsername
	settings.MQTTPassword = existing.MQTTPassword
	settings.MQTTPasswordSaved = false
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
	if update.ScheduleEnabled != nil {
		settings.ScheduleEnabled = *update.ScheduleEnabled
	}
	if update.ScheduleOff != nil {
		settings.ScheduleOff = *update.ScheduleOff
	}
	if update.ScheduleOn != nil {
		settings.ScheduleOn = *update.ScheduleOn
	}
	if update.DimPercent != nil {
		settings.DimPercent = *update.DimPercent
	}
	if update.MQTTEnabled != nil {
		settings.MQTTEnabled = *update.MQTTEnabled
	}
	if update.MQTTHost != nil {
		settings.MQTTHost = strings.TrimSpace(*update.MQTTHost)
	}
	if update.MQTTPort != nil {
		settings.MQTTPort = *update.MQTTPort
	}
	if update.MQTTPhoto != nil {
		settings.MQTTPhoto = *update.MQTTPhoto
	} else if settings.MQTTHost == existing.MQTTHost && settings.MQTTPort == existing.MQTTPort {
		settings.MQTTPhoto = existing.MQTTPhoto
	}
	if update.MQTTUsername != nil {
		settings.MQTTUsername = strings.TrimSpace(*update.MQTTUsername)
	}
	// A blank password keeps the saved one. Removing the username also removes the password.
	if update.MQTTPassword != nil && *update.MQTTPassword != "" {
		settings.MQTTPassword = *update.MQTTPassword
	}
	if settings.MQTTUsername == "" {
		settings.MQTTPassword = ""
	}
	valid := filepath.IsAbs(settings.Folder) && !strings.ContainsAny(settings.Folder, "\x00\r\n") &&
		validDisplayText(settings.WeatherLocation, 100) &&
		slices.Contains([]int{5, 10, 15, 30, 60, 300, 900, 3600, 86400}, settings.Seconds) &&
		slices.Contains([]string{"folder", "newest", "shuffle"}, settings.Order) &&
		slices.Contains([]string{"instant", "fade"}, settings.Transition) &&
		slices.Contains([]string{"fit", "fill"}, settings.Display) &&
		slices.Contains([]string{"system", "manual", "ambient"}, settings.BrightnessMode) &&
		settings.BrightnessPercent >= 8 && settings.BrightnessPercent <= 100 &&
		validScheduleTime(settings.ScheduleOff) && validScheduleTime(settings.ScheduleOn) &&
		settings.ScheduleOff != settings.ScheduleOn &&
		settings.DimPercent >= 8 && settings.DimPercent <= 100 &&
		validBrokerHost(settings.MQTTHost) && (settings.MQTTHost != "" || !settings.MQTTEnabled) &&
		settings.MQTTPort >= 1 && settings.MQTTPort <= 65535 &&
		validDisplayText(settings.MQTTUsername, 100) && validDisplayText(settings.MQTTPassword, 200)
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
	current.MQTTPhoto = m.sharesPhoto(current)
	settings, valid := decodeSettings(http.MaxBytesReader(w, r.Body, 8<<10), current)
	if !valid {
		http.Error(w, "Invalid slideshow settings.", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	share := settings.MQTTPhoto && settings.MQTTEnabled
	settings.MQTTPhoto = false
	saved, err := m.saveSettings(ctx, settings)
	if err != nil {
		http.Error(w, err.message, err.status)
		return
	}
	saved.MQTTPhoto = share
	if m.thumbs != nil && m.setPhotoSharing(saved) != nil {
		http.Error(w, "Slideshow saved, but photo sharing could not be updated.", http.StatusInternalServerError)
		return
	}
	sendJSON(w, publicSettings(saved))
}

type playerError struct {
	status  int
	message string
}

// saveSettings sends complete settings to the slideshow and waits until it saves them.
// The caller holds the playback controls lock.
func (m *manager) saveSettings(ctx context.Context, settings frameSettings) (frameSettings, *playerError) {
	payload, _ := json.Marshal(settings)
	if err := playerBroadcast(ctx, settingsAction, "settings", string(payload)); err != nil {
		return settings, err
	}
	settings.DashboardToken = ""
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		if saved, ok := m.currentSettings(); ok && saved == settings {
			return saved, nil
		}
		select {
		case <-ctx.Done():
			return settings, &playerError{http.StatusGatewayTimeout, "Settings were sent. Reload them to confirm the frame saved them."}
		case <-ticker.C:
		}
	}
}

// playerBroadcast delivers an ordered broadcast with string extras to the slideshow.
func playerBroadcast(ctx context.Context, action string, extras ...string) *playerError {
	args := []string{"/system/bin/am", "broadcast", "--receiver-foreground", "-a", action, "-p", playerPackage}
	for i := 0; i+1 < len(extras); i += 2 {
		args = append(args, "--es", extras[i], extras[i+1])
	}
	command := exec.CommandContext(ctx, "/system/bin/sh", args...)
	command.Env = append(os.Environ(), "PATH=/system/bin:/system/xbin")
	output, err := command.CombinedOutput()
	if err != nil {
		log.Printf("broadcast %s: %v", action, err)
		return &playerError{http.StatusServiceUnavailable, "Could not reach Aqua Photos on the frame."}
	}
	result := strings.TrimSpace(string(output))
	if _, data, rejected := strings.Cut(result, "Broadcast completed: result=1, data=\""); rejected {
		return &playerError{http.StatusUnprocessableEntity, strings.TrimSuffix(data, "\"")}
	}
	if !strings.HasSuffix(result, "Broadcast completed: result=-1") {
		if action == settingsAction {
			return &playerError{http.StatusServiceUnavailable, "Open the current version of Aqua Photos on the frame to edit its settings."}
		}
		return &playerError{http.StatusServiceUnavailable, "Open the current version of Aqua Photos on the frame to control the slideshow."}
	}
	return nil
}

// validBrokerHost accepts an empty value, a hostname, or an IP address.
func validBrokerHost(value string) bool {
	if net.ParseIP(value) != nil {
		return true
	}
	if value == "" {
		return true
	}
	if len(value) > 253 {
		return false
	}
	for label := range strings.SplitSeq(value, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' ||
			strings.ContainsFunc(label, func(r rune) bool {
				return !(r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z')
			}) {
			return false
		}
	}
	return true
}

// Schedule times use the 24-hour HH:MM form of an HTML time input.
func validScheduleTime(value string) bool {
	parsed, err := time.Parse("15:04", value)
	return err == nil && parsed.Format("15:04") == value
}

// scheduleTime formats minutes after midnight as HH:MM.
func scheduleTime(minutes int) string {
	return fmt.Sprintf("%02d:%02d", minutes/60, minutes%60)
}

func validDisplayText(value string, maximum int) bool {
	return utf8.RuneCountInString(value) <= maximum && !strings.ContainsFunc(value, unicode.IsControl)
}
