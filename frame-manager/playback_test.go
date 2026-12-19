package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSettingsUpdateRequiresACompleteValidDocument(t *testing.T) {
	want := defaultFrameSettings()
	want.ShowClock = false
	data, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := decodeSettings(strings.NewReader(string(data)), defaultFrameSettings()); !ok || got != want {
		t.Fatalf("decodeSettings = %+v, %t", got, ok)
	}
	existing := want
	existing.ShowInfo = false
	existing.WeatherLocation = "Boulder, Colorado"
	existing.ShowDailyForecast = true
	existing.ShowHourlyForecast = true
	existing.ScheduleEnabled = true
	existing.ScheduleOff = "22:30"
	legacy := strings.Replace(string(data), `"showInfo":true,"weatherLocation":"","showDailyForecast":false,"showHourlyForecast":false,`, "", 1)
	legacy = strings.Replace(legacy, `,"scheduleEnabled":false,"scheduleOff":"21:00","scheduleOn":"06:00","dimPercent":20`, "", 1)
	if got, ok := decodeSettings(strings.NewReader(legacy), existing); !ok || got != existing {
		t.Fatalf("legacy settings changed the existing overlay: %+v, %t", got, ok)
	}
	for _, unknown := range []string{
		strings.Replace(string(data), `"showClock":false,`, "", 1),
		strings.Replace(string(data), `"seconds":15`, `"seconds":1`, 1),
		strings.Replace(string(data), `"brightnessPercent":70`, `"brightnessPercent":101`, 1),
		strings.Replace(string(data), `"scheduleOff":"21:00"`, `"scheduleOff":"9pm"`, 1),
		strings.Replace(string(data), `"scheduleOn":"06:00"`, `"scheduleOn":"21:00"`, 1),
		strings.Replace(string(data), `"dimPercent":20`, `"dimPercent":5`, 1),
		string(data) + "{}",
	} {
		if got, ok := decodeSettings(strings.NewReader(unknown), defaultFrameSettings()); ok {
			t.Fatalf("accepted invalid update %s as %+v", unknown, got)
		}
	}
}

func TestBrokerSettingsKeepTheSavedPassword(t *testing.T) {
	existing := defaultFrameSettings()
	existing.MQTTEnabled, existing.MQTTHost = true, "192.0.2.44"
	existing.MQTTUsername, existing.MQTTPassword = "aqua", "broker secret"
	data, err := json.Marshal(publicSettings(existing))
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := decodeSettings(strings.NewReader(string(data)), existing); !ok || got != existing {
		t.Fatalf("a blank password replaced the saved one: %+v, %t", got, ok)
	}
	changed := strings.Replace(string(data), `"mqttUsername":"aqua"`, `"mqttUsername":"aqua","mqttPassword":"new secret"`, 1)
	if got, ok := decodeSettings(strings.NewReader(changed), existing); !ok || got.MQTTPassword != "new secret" {
		t.Fatalf("password update = %+v, %t", got, ok)
	}
	removed := strings.Replace(string(data), `"mqttUsername":"aqua"`, `"mqttUsername":""`, 1)
	if got, ok := decodeSettings(strings.NewReader(removed), existing); !ok || got.MQTTPassword != "" {
		t.Fatalf("removing the username kept the password: %+v, %t", got, ok)
	}
	for _, invalid := range []string{
		strings.Replace(string(data), `"mqttHost":"192.0.2.44"`, `"mqttHost":""`, 1),
		strings.Replace(string(data), `"mqttHost":"192.0.2.44"`, `"mqttHost":"bad host"`, 1),
		strings.Replace(string(data), `"mqttPort":1883`, `"mqttPort":70000`, 1),
	} {
		if got, ok := decodeSettings(strings.NewReader(invalid), existing); ok {
			t.Fatalf("accepted invalid broker settings %s as %+v", invalid, got)
		}
	}
}

func TestPhotoSharingSettings(t *testing.T) {
	existing := defaultFrameSettings()
	existing.MQTTEnabled, existing.MQTTHost, existing.MQTTPhoto = true, "example.org", true
	data, err := json.Marshal(publicSettings(existing))
	if err != nil {
		t.Fatal(err)
	}
	legacy := strings.Replace(string(data), `"mqttPhoto":true,`, "", 1)
	if got, ok := decodeSettings(strings.NewReader(legacy), existing); !ok || !got.MQTTPhoto {
		t.Fatal("an older client should preserve sharing for the same broker")
	}
	changed := strings.Replace(legacy, "example.org", "example.net", 1)
	if got, ok := decodeSettings(strings.NewReader(changed), existing); !ok || got.MQTTPhoto {
		t.Fatal("an older client should not enable sharing on a new broker")
	}
	existing.MQTTPhoto = false
	if got, ok := decodeSettings(strings.NewReader(string(data)), existing); !ok || !got.MQTTPhoto {
		t.Fatal("could not enable sharing")
	}
}

func TestPlaybackPreferences(t *testing.T) {
	state, err := parsePlaybackPreferences([]byte(`<map><boolean name="paused" value="true"/><string name="current">/storage/summer &amp; autumn.jpg</string></map>`))
	if err != nil || !state.Paused || state.Current != "/storage/summer & autumn.jpg" {
		t.Fatalf("playback preferences = %+v, %v", state, err)
	}
	if state.Settings.BrightnessMode != "ambient" {
		t.Fatalf("default brightness mode = %q, want ambient", state.Settings.BrightnessMode)
	}
}

func TestReadsAllSlideshowSettings(t *testing.T) {
	source := `<map>
		<string name="folder">/storage/emulated/0/Pictures/Family</string>
		<int name="seconds" value="60"/>
		<int name="album_order" value="2"/>
		<boolean name="fade" value="true"/>
		<boolean name="fill" value="true"/>
		<boolean name="show_clock" value="true"/>
		<boolean name="show_info" value="false"/>
		<boolean name="show_daily_forecast" value="true"/>
		<boolean name="show_hourly_forecast" value="true"/>
		<string name="weather_location">Boulder, Colorado</string>
		<int name="brightness_mode" value="1"/>
		<int name="brightness_percent" value="38"/>
		<boolean name="schedule" value="true"/>
		<int name="schedule_off" value="1350"/>
		<int name="schedule_on" value="390"/>
		<int name="dim_percent" value="15"/>
		<float name="sun_latitude" value="40.015"/>
		<boolean name="mqtt_enabled" value="true"/>
		<string name="mqtt_host">192.0.2.44</string>
		<int name="mqtt_port" value="1884"/>
		<string name="mqtt_username">aqua</string>
		<string name="mqtt_password">broker secret</string>
	</map>`
	snapshot, err := parsePlaybackPreferences([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "playback.json")
	data, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	manager := manager{playback: &framePlayback{stateFile: path}}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/settings", nil)
	response := httptest.NewRecorder()
	manager.readSettings(response, request)
	var got frameSettings
	err = json.Unmarshal(response.Body.Bytes(), &got)
	want := frameSettings{Folder: "/storage/emulated/0/Pictures/Family", Seconds: 60,
		Order: "shuffle", Transition: "fade", Display: "fill", ShowClock: true,
		BrightnessMode: "manual", BrightnessPercent: 38, WeatherLocation: "Boulder, Colorado",
		ShowDailyForecast: true, ShowHourlyForecast: true,
		ScheduleEnabled: true, ScheduleOff: "22:30", ScheduleOn: "06:30", DimPercent: 15,
		MQTTEnabled: true, MQTTHost: "192.0.2.44", MQTTPort: 1884, MQTTUsername: "aqua", MQTTPasswordSaved: true}
	if response.Code != http.StatusOK || err != nil || got != want || strings.Contains(response.Body.String(), "broker secret") {
		t.Fatalf("settings status %d, response = %+v, %v", response.Code, got, err)
	}
}

func TestPlaybackRenderingSurvivesSnapshotAndAPI(t *testing.T) {
	state, err := parsePlaybackPreferences([]byte(`<map>
		<boolean name="fill" value="true"/>
		<int name="screen_width" value="1536"/><int name="screen_height" value="2048"/>
		<int name="photo_width" value="2400"/><int name="photo_height" value="1600"/>
	</map>`))
	want := frameRendering{ScreenWidth: 1536, ScreenHeight: 2048, PhotoWidth: 2400, PhotoHeight: 1600, Fill: true}
	if err != nil || state.frameRendering != want {
		t.Fatalf("playback rendering = %+v, %v", state.frameRendering, err)
	}
	snapshot, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	var restored playbackPreferences
	if err := json.Unmarshal(snapshot, &restored); err != nil || restored != state {
		t.Fatalf("restored playback = %+v, %v", restored, err)
	}
	response, err := json.Marshal(playbackView{frameRendering: restored.frameRendering})
	if err != nil {
		t.Fatal(err)
	}
	const expected = `{"available":false,"paused":false,"screenWidth":1536,"screenHeight":2048,"photoWidth":2400,"photoHeight":1600,"fill":true}`
	if string(response) != expected {
		t.Fatalf("playback response = %s", response)
	}
}

func TestWakeAvailableOnlyForSleepingForegroundFrame(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	path := filepath.Join(dir, "playback.json")
	player := &framePlayback{stateFile: path, checkedAt: time.Now()}
	m := manager{root: root, playback: player}
	for _, tc := range []struct{ active, asleep, photo, wantWake bool }{
		{true, true, true, true}, {true, true, false, true}, {true, false, true, false}, {false, true, true, false},
	} {
		player.active = tc.active
		state := playbackPreferences{Asleep: tc.asleep, Paused: true}
		if tc.photo {
			state.Current = filepath.Join(dir, "current.jpg")
		}
		data, err := json.Marshal(state)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		view, err := m.playbackView(t.Context(), time.Minute)
		if err != nil || view.CanWake != tc.wantWake || view.Available != (tc.active && tc.photo) {
			t.Errorf("%+v: view = %+v, err = %v", tc, view, err)
		}
	}
}

func TestWakeActionRequiresPlaybackService(t *testing.T) {
	for action, want := range map[string]int{"wake": http.StatusConflict, "invalid": http.StatusBadRequest} {
		request := httptest.NewRequest(http.MethodPost, "/api/v1/playback", strings.NewReader(`{"action":"`+action+`"}`))
		response := httptest.NewRecorder()
		(&manager{}).controlPlayback(response, request)
		if response.Code != want {
			t.Errorf("%s: got %d, want %d", action, response.Code, want)
		}
	}
}
