package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDashboardSettings(t *testing.T) {
	server := "https://ha.example.org:8123"
	existing := defaultFrameSettings()
	existing.DashboardURL = server
	existing.DashboardEntities = "light.desk,sensor.temperature"
	existing.DashboardTokenSaved = true

	decode := func(fields string) (frameSettings, bool) {
		data, err := json.Marshal(defaultFrameSettings())
		if err != nil {
			t.Fatal(err)
		}
		var payloadFields map[string]any
		if err := json.Unmarshal(data, &payloadFields); err != nil {
			t.Fatal(err)
		}
		delete(payloadFields, "dashboardUrl")
		delete(payloadFields, "dashboardEntities")
		delete(payloadFields, "dashboardTokenSaved")
		if err := json.Unmarshal([]byte("{"+strings.TrimSuffix(fields, ",")+"}"), &payloadFields); err != nil {
			t.Fatal(err)
		}
		body, err := json.Marshal(payloadFields)
		if err != nil {
			t.Fatal(err)
		}
		payload := string(body)
		return decodeSettings(strings.NewReader(payload), existing)
	}
	if got, ok := decode(""); !ok || got != existing {
		t.Fatal("legacy update lost dashboard settings")
	}
	if got, ok := decode(`"dashboardEntities":"light.desk, sensor.temperature, light.desk",`); !ok || got != existing {
		t.Fatal("entity list should retain order, remove duplicates and reuse the saved token")
	}
	if got, ok := decode(`"dashboardUrl":"","dashboardEntities":"",`); !ok || got != defaultFrameSettings() {
		t.Fatal("clearing dashboard should also forget the token")
	}
	if got, ok := decode(`"dashboardUrl":"https://new.example/lovelace/0","dashboardEntities":"",`); !ok || got.DashboardTokenSaved {
		t.Fatal("switching to a web dashboard should forget the token")
	}
	for _, invalid := range []string{
		`"dashboardUrl":"https://new.example","dashboardTokenSaved":true,`,
		`"dashboardUrl":"http://ha.example.org:8123",`,
		`"dashboardUrl":"https://ha.example.org:65536","dashboardEntities":"",`,
		`"dashboardUrl":"https://ha.example.org:0","dashboardEntities":"",`,
		`"dashboardUrl":"https://user:pass@ha.example.org","dashboardToken":"test",`,
		`"dashboardUrl":"javascript:alert(1)","dashboardEntities":"",`,
		`"dashboardUrl":"https://new.example/lovelace","dashboardToken":"test",`,
		`"dashboardEntities":"light.desk/../../config",`,
		`"dashboardToken":"has spaces",`,
	} {
		if _, ok := decode(invalid); ok {
			t.Errorf("accepted invalid dashboard %s", invalid)
		}
	}
	got, ok := decode(`"dashboardUrl":"https://new.example","dashboardToken":"new-secret",`)
	if !ok || !got.DashboardTokenSaved || got.DashboardToken != "new-secret" {
		t.Fatal("new token was not accepted")
	}
	data, err := json.Marshal(publicSettings(got))
	if err != nil || strings.Contains(string(data), "new-secret") {
		t.Fatal("API exposed dashboard token")
	}

	// Android accepts some addresses these rules reject. Keeping one must not block other settings.
	existing.DashboardURL = "https://ha.example.org./"
	if got, ok := decode(`"seconds":60,`); !ok || got.DashboardURL != existing.DashboardURL || !got.DashboardTokenSaved || got.Seconds != 60 {
		t.Fatal("an unchanged dashboard blocked an unrelated settings change")
	}
	if _, ok := decode(`"dashboardToken":"other-secret",`); ok {
		t.Fatal("a new token for an address the manager rejects was accepted")
	}
}

func TestDashboardTokenIsExcludedFromPlaybackSnapshot(t *testing.T) {
	state, err := parsePlaybackPreferences([]byte(`<map>
      <string name="home_assistant_dashboard">http://ha.local:8123</string>
      <string name="home_assistant_entities">light.desk</string>
      <string name="home_assistant_token">private-token</string>
    </map>`))
	if err != nil || state.Settings.DashboardURL != "http://ha.local:8123" ||
		state.Settings.DashboardEntities != "light.desk" || !state.Settings.DashboardTokenSaved {
		t.Fatal("dashboard preferences missing")
	}
	data, err := json.Marshal(state)
	if err != nil || strings.Contains(string(data), "private-token") {
		t.Fatal("snapshot exposed dashboard token")
	}
}
