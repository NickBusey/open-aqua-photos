package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
)

func TestHomeAssistantDiscoveryDescribesTheFrame(t *testing.T) {
	if id := frameDeviceID(context.Background(), "Example’s frame"); id != "aqua_example_s_frame" {
		t.Fatalf("device id = %q", id)
	}
	h := &homeAssistant{m: &manager{name: "Example’s frame", build: buildDetails{Version: "1.0"}}, id: "aqua_test", base: "aqua/aqua_test"}
	data, err := json.Marshal(h.discovery())
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Device     struct{ Name string } `json:"device"`
		Components map[string]struct {
			Platform     string `json:"platform"`
			ImageTopic   string `json:"image_topic"`
			ContentType  string `json:"content_type"`
			StateTopic   string `json:"state_topic"`
			CommandTopic string `json:"command_topic"`
			UniqueID     string `json:"unique_id"`
		} `json:"components"`
	}
	if err := json.Unmarshal(data, &config); err != nil || config.Device.Name != "Example’s frame" {
		t.Fatalf("discovery = %s, %v", data, err)
	}
	for key, want := range map[string]string{"current_photo": "image", "screen": "light", "lux": "sensor", "brightness_mode": "select", "next": "button"} {
		entry := config.Components[key]
		if entry.Platform != want || entry.UniqueID != "aqua_test_"+key {
			t.Fatalf("%s component = %+v", key, entry)
		}
	}
	if photo := config.Components["current_photo"]; photo.ImageTopic != "aqua/aqua_test/current_photo" || photo.ContentType != "image/jpeg" {
		t.Fatalf("photo = %+v", photo)
	}
	if config.Components["screen"].CommandTopic != "aqua/aqua_test/screen/set" || config.Components["lux"].StateTopic != "aqua/aqua_test/lux" {
		t.Fatalf("topics = %+v", config.Components)
	}
}

type publishedToken struct{ mqtt.Token }

func (publishedToken) WaitTimeout(time.Duration) bool { return true }
func (publishedToken) Error() error                   { return nil }

type photoClient struct {
	mqtt.Client
	photos    [][]byte
	available string
	t         *testing.T
}

func (c *photoClient) Publish(topic string, qos byte, retained bool, payload any) mqtt.Token {
	switch topic {
	case "aqua/test/current_photo":
		if retained {
			c.t.Fatal("broker must not retain photos")
		}
		c.photos = append(c.photos, payload.([]byte))
	case "aqua/test/photo_available":
		c.available = payload.(string)
	}
	return publishedToken{}
}

func TestCurrentPhoto(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	m := &manager{root: root, thumbs: &thumbnailCache{dir: t.TempDir(), slot: make(chan struct{}, 1)}}
	m.playback = &framePlayback{stateFile: filepath.Join(t.TempDir(), "playback.json")}
	client := &photoClient{t: t}
	h := &homeAssistant{client: client, m: m, base: "aqua/test", sent: map[string]string{}}
	state := playbackPreferences{Current: filepath.Join(root.Name(), "slide.png"), Settings: frameSettings{Folder: root.Name(), MQTTEnabled: true, MQTTHost: "broker", MQTTPort: 1883}}
	write := func(width int) {
		t.Helper()
		var buf bytes.Buffer
		if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, width, 100))); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(state.Current, buf.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	savePlayback := func(latest playbackPreferences) {
		t.Helper()
		data, err := json.Marshal(latest)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(m.playback.stateFile, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(count int, available string) {
		savePlayback(state)
		t.Helper()
		h.publishPhoto(t.Context(), state)
		if len(client.photos) != count || client.available != available {
			t.Fatalf("got %d photos, availability %q", len(client.photos), client.available)
		}
	}
	write(800)
	check(0, "offline")
	state.Settings.MQTTPhoto = true
	if err := m.setPhotoSharing(state.Settings); err != nil {
		t.Fatal(err)
	}
	asleep := state
	asleep.Asleep = true
	savePlayback(asleep)
	h.publishPhoto(t.Context(), state)
	if len(client.photos) != 0 || client.available != "offline" {
		t.Fatal("published a stale preview after the screen went to sleep")
	}
	check(1, "online")
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(client.photos[0]))
	if err != nil || cfg.Width != 384 || cfg.Height != 48 {
		t.Fatalf("JPEG = %+v, %v", cfg, err)
	}
	check(1, "online")
	write(200)
	check(2, "online")
	state.Paused = true
	h.announce(client)
	if time.Until(h.photoRefresh) > 6*time.Second {
		t.Fatal("missing refresh after HA restart")
	}
	h.photoRefresh = time.Now()
	check(3, "online")
	state.Asleep = true
	check(3, "offline")
	state.Asleep = false
	check(4, "online")
	state.Settings.MQTTHost = "other"
	check(4, "offline")
	state.Settings.MQTTHost = "broker"
	state.Current = filepath.Join(root.Name(), "..", "outside.jpg")
	check(4, "offline")
	state.Current = filepath.Join(root.Name(), "next.png")
	write(300)
	check(5, "online")
	state.Settings.MQTTPhoto = false
	if err := m.setPhotoSharing(state.Settings); err != nil {
		t.Fatal(err)
	}
	check(5, "offline")
}
