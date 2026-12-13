package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"

	"openaquaphotos/framestats"
)

const (
	controlAction       = playerPackage + ".action.CONTROL"
	discoveryPrefix     = "homeassistant"
	measurementInterval = 30 * time.Second
)

var brightnessModes = map[string]string{"system": "System default", "manual": "Manual", "ambient": "Ambient light"}

type brokerConfig struct {
	host, username, password string
	port                     int
}

// homeAssistant mirrors the frame as an MQTT device that Home Assistant discovers. It runs
// with the manager's shell identity and controls the slideshow the same way the web page does.
type homeAssistant struct {
	m            *manager
	id           string
	base         string
	client       mqtt.Client
	config       brokerConfig
	commands     chan [2]string
	mu           sync.Mutex
	sent         map[string]string
	photoRefresh time.Time
	cpu          framestats.CPUTicks
	cpuOK        bool
}

func (m *manager) runHomeAssistant(ctx context.Context) {
	id := frameDeviceID(ctx, m.name)
	h := &homeAssistant{m: m, id: id, base: "aqua/" + id, commands: make(chan [2]string, 16), sent: map[string]string{}}
	go h.runCommands(ctx)
	defer h.disconnect()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	var measuredAt time.Time
	for {
		state, ok := m.playbackState()
		config := brokerConfig{}
		if ok && state.Settings.MQTTEnabled && state.Settings.MQTTHost != "" {
			config = brokerConfig{state.Settings.MQTTHost, state.Settings.MQTTUsername,
				state.Settings.MQTTPassword, state.Settings.MQTTPort}
		}
		if config != h.config {
			h.disconnect()
			h.config = config
			if config.host != "" {
				h.connect()
				measuredAt = time.Time{}
			}
		}
		if h.client != nil && h.client.IsConnectionOpen() {
			h.publishState(state)
			h.publishPhoto(ctx, state)
			if time.Since(measuredAt) >= measurementInterval {
				h.publishMeasurements(ctx)
				measuredAt = time.Now()
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// frameDeviceID returns a stable identifier for discovery topics and entity IDs.
func frameDeviceID(ctx context.Context, name string) string {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	value := name
	if output, err := exec.CommandContext(ctx, "/system/bin/getprop", "ro.serialno").Output(); err == nil && strings.TrimSpace(string(output)) != "" {
		value = strings.TrimSpace(string(output))
	}
	var id strings.Builder
	for _, r := range strings.ToLower(value) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			id.WriteRune(r)
		} else if id.Len() > 0 && !strings.HasSuffix(id.String(), "_") {
			id.WriteByte('_')
		}
	}
	return "aqua_" + strings.Trim(id.String(), "_")
}

func (m *manager) playbackState() (playbackPreferences, bool) {
	var state playbackPreferences
	if m.playback == nil {
		return state, false
	}
	data, err := os.ReadFile(m.playback.stateFile)
	return state, err == nil && json.Unmarshal(data, &state) == nil && state.Settings.Folder != ""
}

func (h *homeAssistant) connect() {
	options := mqtt.NewClientOptions().
		AddBroker("tcp://"+net.JoinHostPort(h.config.host, strconv.Itoa(h.config.port))).
		SetClientID("open-aqua-photos-"+h.id).
		SetUsername(h.config.username).SetPassword(h.config.password).
		SetKeepAlive(60*time.Second).SetConnectTimeout(10*time.Second).
		SetAutoReconnect(true).SetConnectRetry(true).SetMaxReconnectInterval(2*time.Minute).
		SetWill(h.base+"/availability", "offline", 1, true).
		SetOnConnectHandler(h.connected).
		SetConnectionLostHandler(func(_ mqtt.Client, err error) { log.Printf("Home Assistant MQTT connection lost: %v", err) })
	h.client = mqtt.NewClient(options)
	h.client.Connect()
	log.Printf("connecting to Home Assistant MQTT broker %s:%d as %s", h.config.host, h.config.port, h.id)
}

func (h *homeAssistant) disconnect() {
	if h.client == nil {
		return
	}
	if h.client.IsConnectionOpen() {
		h.client.Publish(h.base+"/availability", 1, true, "offline").WaitTimeout(2 * time.Second)
	}
	h.client.Disconnect(500)
	h.client = nil
}

func (h *homeAssistant) connected(client mqtt.Client) {
	log.Printf("connected to Home Assistant MQTT broker as %s", h.id)
	h.mu.Lock()
	clear(h.sent)
	h.mu.Unlock()
	client.Subscribe(h.base+"/+/set", 0, h.received)
	client.Subscribe(h.base+"/+/press", 0, h.received)
	// Home Assistant asks devices to announce themselves again after it restarts.
	client.Subscribe(discoveryPrefix+"/status", 0, func(_ mqtt.Client, message mqtt.Message) {
		if string(message.Payload()) == "online" {
			h.announce(client)
		}
	})
	h.announce(client)
}

func (h *homeAssistant) announce(client mqtt.Client) {
	payload, _ := json.Marshal(h.discovery())
	client.Publish(discoveryPrefix+"/device/"+h.id+"/config", 1, true, payload)
	client.Publish(h.base+"/availability", 1, true, "online")
	// Allow Home Assistant to subscribe after discovery, even on a paused slide.
	h.mu.Lock()
	h.photoRefresh = time.Now().Add(5 * time.Second)
	h.mu.Unlock()
}

func (h *homeAssistant) discovery() map[string]any {
	component := func(platform, key, name string, extra map[string]any) map[string]any {
		entry := map[string]any{"platform": platform, "unique_id": h.id + "_" + key, "name": name,
			"default_entity_id": platform + "." + h.id + "_" + key}
		if platform != "image" {
			entry["availability_topic"] = h.base + "/availability"
		}
		for k, v := range extra {
			entry[k] = v
		}
		return entry
	}
	topic := func(key string) string { return h.base + "/" + key }
	diagnostic := func(unit, class string) map[string]any {
		extra := map[string]any{"entity_category": "diagnostic", "state_class": "measurement", "unit_of_measurement": unit}
		if class != "" {
			extra["device_class"] = class
		}
		return extra
	}
	modes := make([]string, 0, len(brightnessModes))
	for _, mode := range []string{"system", "manual", "ambient"} {
		modes = append(modes, brightnessModes[mode])
	}
	measurement := func(key string, extra map[string]any) map[string]any {
		extra["state_topic"] = topic(key)
		return extra
	}
	return map[string]any{
		"device": map[string]any{"identifiers": []string{h.id}, "name": h.m.name,
			"manufacturer": "Open Aqua Photos", "model": "Aqua frame", "sw_version": h.m.build.Version},
		"origin": map[string]any{"name": "Open Aqua Photos", "sw_version": h.m.build.Version},
		"components": map[string]any{
			"current_photo": component("image", "current_photo", "Current photo", map[string]any{
				"image_topic": topic("current_photo"), "content_type": "image/jpeg",
				"availability_mode": "all", "availability": []map[string]string{
					{"topic": topic("availability")}, {"topic": topic("photo_available")},
				}}),
			"screen": component("light", "screen", "Screen", map[string]any{
				"schema": "json", "state_topic": topic("screen"), "command_topic": topic("screen/set"),
				"brightness": true, "brightness_scale": 100, "supported_color_modes": []string{"brightness"},
				"icon": "mdi:monitor"}),
			"brightness_mode": component("select", "brightness_mode", "Brightness mode", map[string]any{
				"state_topic": topic("brightness_mode"), "command_topic": topic("brightness_mode/set"),
				"options": modes, "entity_category": "config", "icon": "mdi:brightness-auto"}),
			"schedule": component("switch", "schedule", "Display schedule", map[string]any{
				"state_topic": topic("schedule"), "command_topic": topic("schedule/set"),
				"entity_category": "config", "icon": "mdi:calendar-clock"}),
			"slideshow": component("switch", "slideshow", "Slideshow", map[string]any{
				"state_topic": topic("slideshow"), "command_topic": topic("slideshow/set"), "icon": "mdi:play-pause"}),
			"next": component("button", "next", "Next photo", map[string]any{
				"command_topic": topic("next/press"), "icon": "mdi:skip-next"}),
			"previous": component("button", "previous", "Previous photo", map[string]any{
				"command_topic": topic("previous/press"), "icon": "mdi:skip-previous"}),
			"lux": component("sensor", "lux", "Ambient light", measurement("lux", map[string]any{
				"device_class": "illuminance", "unit_of_measurement": "lx", "state_class": "measurement"})),
			"temperature": component("sensor", "temperature", "Temperature", measurement("temperature", diagnostic("°C", "temperature"))),
			"cpu":         component("sensor", "cpu", "CPU usage", measurement("cpu", diagnostic("%", ""))),
			"storage":     component("sensor", "storage", "Album storage used", measurement("storage", diagnostic("%", ""))),
		},
	}
}

func onOff(on bool) string {
	if on {
		return "ON"
	}
	return "OFF"
}

func (h *homeAssistant) publishState(state playbackPreferences) {
	screen, _ := json.Marshal(map[string]any{"state": onOff(!state.Asleep),
		"brightness": state.Settings.BrightnessPercent, "color_mode": "brightness"})
	h.publish("screen", string(screen))
	h.publish("brightness_mode", brightnessModes[state.Settings.BrightnessMode])
	h.publish("schedule", onOff(state.Settings.ScheduleEnabled))
	h.publish("slideshow", onOff(!state.Paused))
}

// Photo bytes are never retained. Re-send after discovery and periodically so
// a late subscriber can catch up even when playback is paused.
func (h *homeAssistant) publishPhoto(ctx context.Context, state playbackPreferences) {
	if !h.m.sharesPhoto(state.Settings) || state.Asleep {
		h.photoUnavailable()
		return
	}
	path, err := filepath.Rel(h.m.root.Name(), state.Current)
	if err != nil || !validPhoto(path) {
		h.photoUnavailable()
		return
	}
	file, info, err := h.m.openPhoto(path)
	if err != nil {
		h.photoUnavailable()
		return
	}
	defer file.Close()
	stamp := fmt.Sprintf("%s/%x", path, thumbnailVersion(info))
	h.mu.Lock()
	now := time.Now()
	if h.sent["current_photo"] == stamp && now.Before(h.photoRefresh) {
		h.mu.Unlock()
		return
	}
	// Remember failed decodes too, so a corrupt slide cannot occupy the
	// thumbnail decoder on every poll. Reconnect clears the stamp.
	h.sent["current_photo"] = stamp
	if !now.Before(h.photoRefresh) {
		h.photoRefresh = now.Add(5 * time.Minute)
	}
	h.mu.Unlock()

	data, _, err := h.m.photoThumbnail(ctx, file, info, path, false)
	if err != nil {
		h.publish("photo_available", "offline")
		return
	}
	// Decoding may have waited behind other thumbnails. Confirm the slide
	// is still visible and consent still applies to this connection.
	latest, ok := h.m.playbackState()
	if !ok || latest.Asleep || latest.Current != state.Current ||
		latest.Settings.photoBroker() != state.Settings.photoBroker() || !h.m.sharesPhoto(latest.Settings) {
		h.photoUnavailable()
		return
	}
	token := h.client.Publish(h.base+"/current_photo", 0, false, data)
	if !token.WaitTimeout(2*time.Second) || token.Error() != nil {
		h.photoUnavailable()
		return
	}
	h.publish("photo_available", "online")
}

func (h *homeAssistant) photoUnavailable() {
	h.mu.Lock()
	delete(h.sent, "current_photo")
	h.mu.Unlock()
	h.publish("photo_available", "offline")
}

func (h *homeAssistant) publishMeasurements(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if lux := lightReading(ctx); lux != nil {
		h.publish("lux", formatReading(*lux))
	}
	var hottest *float64
	for _, reading := range temperatures() {
		if hottest == nil || reading.Celsius > *hottest {
			hottest = &reading.Celsius
		}
	}
	if hottest != nil {
		h.publish("temperature", formatReading(*hottest))
	}
	ticks, ok := framestats.ParseCPUTicks(readText("/proc/stat"))
	if ok && h.cpuOK {
		if percent := framestats.CPUPercent(h.cpu, ticks); percent != nil {
			h.publish("cpu", formatReading(*percent))
		}
	}
	h.cpu, h.cpuOK = ticks, ok
	if storage := albumStorage(h.m.root.Name()); storage != nil && storage.TotalKiB > 0 {
		h.publish("storage", formatReading(100*float64(storage.UsedKiB)/float64(storage.TotalKiB)))
	}
}

func formatReading(value float64) string {
	return strconv.FormatFloat(math.Round(value*10)/10, 'f', -1, 64)
}

// publish sends a retained state only when it differs from the last one sent.
func (h *homeAssistant) publish(key, payload string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.sent[key] == payload {
		return
	}
	h.sent[key] = payload
	h.client.Publish(h.base+"/"+key, 0, true, payload)
}

func (h *homeAssistant) received(_ mqtt.Client, message mqtt.Message) {
	key := strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(message.Topic(), h.base+"/"), "/set"), "/press")
	select {
	case h.commands <- [2]string{key, string(message.Payload())}:
	default:
		log.Printf("Home Assistant command %s dropped: the frame is busy", key)
	}
}

func (h *homeAssistant) runCommands(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case command := <-h.commands:
			if err := h.apply(ctx, command[0], command[1]); err != nil {
				log.Printf("Home Assistant %s command: %v", command[0], err)
			}
			// Report the outcome, including a rejected command, without waiting for the next poll.
			h.mu.Lock()
			delete(h.sent, command[0])
			h.mu.Unlock()
		}
	}
}

func (h *homeAssistant) apply(ctx context.Context, key, payload string) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	h.m.playback.controls.Lock()
	defer h.m.playback.controls.Unlock()
	switch key {
	case "screen":
		var command struct {
			State      string `json:"state"`
			Brightness *int   `json:"brightness"`
		}
		if err := json.Unmarshal([]byte(payload), &command); err != nil {
			return fmt.Errorf("invalid screen command %q", payload)
		}
		if command.State == "OFF" {
			return h.control(ctx, "screen", "off")
		}
		if command.Brightness != nil {
			percent := min(100, max(8, *command.Brightness))
			if err := h.updateSettings(ctx, func(s *frameSettings) { s.BrightnessMode, s.BrightnessPercent = "manual", percent }); err != nil {
				return err
			}
		}
		return h.control(ctx, "screen", "on")
	case "brightness_mode":
		for mode, label := range brightnessModes {
			if label == payload {
				return h.updateSettings(ctx, func(s *frameSettings) { s.BrightnessMode = mode })
			}
		}
		return fmt.Errorf("unknown brightness mode %q", payload)
	case "schedule":
		return h.updateSettings(ctx, func(s *frameSettings) { s.ScheduleEnabled = payload == "ON" })
	case "slideshow":
		if payload == "ON" {
			return h.control(ctx, "playback", "play")
		}
		return h.control(ctx, "playback", "pause")
	case "next", "previous":
		return h.control(ctx, "playback", key)
	}
	return fmt.Errorf("unknown command")
}

func (h *homeAssistant) control(ctx context.Context, name, value string) error {
	if err := playerBroadcast(ctx, controlAction, name, value); err != nil {
		return fmt.Errorf("%s", err.message)
	}
	return nil
}

func (h *homeAssistant) updateSettings(ctx context.Context, change func(*frameSettings)) error {
	settings, ok := h.m.currentSettings()
	if !ok {
		return fmt.Errorf("slideshow settings are unavailable")
	}
	change(&settings)
	if _, err := h.m.saveSettings(ctx, settings); err != nil {
		return fmt.Errorf("%s", err.message)
	}
	return nil
}

func albumStorage(dir string) *framestats.Capacity {
	var disk syscall.Statfs_t
	if err := syscall.Statfs(dir, &disk); err != nil || disk.Blocks == 0 {
		return nil
	}
	return &framestats.Capacity{
		UsedKiB:  (int64(disk.Blocks) - int64(disk.Bfree)) * int64(disk.Bsize) / 1024,
		TotalKiB: int64(disk.Blocks) * int64(disk.Bsize) / 1024,
	}
}
