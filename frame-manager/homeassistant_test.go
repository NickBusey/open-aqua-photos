package main

import (
	"context"
	"encoding/json"
	"testing"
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
			StateTopic   string `json:"state_topic"`
			CommandTopic string `json:"command_topic"`
			UniqueID     string `json:"unique_id"`
		} `json:"components"`
	}
	if err := json.Unmarshal(data, &config); err != nil || config.Device.Name != "Example’s frame" {
		t.Fatalf("discovery = %s, %v", data, err)
	}
	for key, want := range map[string]string{"screen": "light", "lux": "sensor", "brightness_mode": "select", "next": "button"} {
		entry := config.Components[key]
		if entry.Platform != want || entry.UniqueID != "aqua_test_"+key {
			t.Fatalf("%s component = %+v", key, entry)
		}
	}
	if config.Components["screen"].CommandTopic != "aqua/aqua_test/screen/set" || config.Components["lux"].StateTopic != "aqua/aqua_test/lux" {
		t.Fatalf("topics = %+v", config.Components)
	}
}
