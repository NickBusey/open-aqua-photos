package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	legacy := strings.Replace(string(data), `"showInfo":true,"weatherLocation":"","showDailyForecast":false,"showHourlyForecast":false,`, "", 1)
	if got, ok := decodeSettings(strings.NewReader(legacy), existing); !ok || got != existing {
		t.Fatalf("legacy settings changed the existing overlay: %+v, %t", got, ok)
	}
	for _, unknown := range []string{
		strings.Replace(string(data), `"showClock":false,`, "", 1),
		strings.Replace(string(data), `"seconds":15`, `"seconds":1`, 1),
		strings.Replace(string(data), `"brightnessPercent":70`, `"brightnessPercent":101`, 1),
		string(data) + "{}",
	} {
		if got, ok := decodeSettings(strings.NewReader(unknown), defaultFrameSettings()); ok {
			t.Fatalf("accepted invalid update %s as %+v", unknown, got)
		}
	}
}

func TestPlaybackPreferencesAndControls(t *testing.T) {
	state, err := parsePlaybackPreferences([]byte(`<map><boolean name="paused" value="true"/><string name="current">/storage/summer &amp; autumn.jpg</string></map>`))
	if err != nil || !state.Paused || state.Current != "/storage/summer & autumn.jpg" {
		t.Fatalf("playback preferences = %+v, %v", state, err)
	}
	nodes := playerNode{Nodes: []playerNode{
		{Package: "other.app", Label: "Pause", Bounds: "[0,0][50,50]"},
		{Package: playerPackage, Label: "Play", Bounds: "[920,1240][1080,1330]"},
	}}
	if _, ok := nodes.find("Pause"); ok {
		t.Fatal("matched another app’s pause button")
	}
	if b, ok := nodes.find("Play"); !ok || b.left != 920 || b.bottom != 1330 {
		t.Fatalf("play bounds = %+v, matched %t", b, ok)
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
		ShowDailyForecast: true, ShowHourlyForecast: true}
	if response.Code != http.StatusOK || err != nil || got != want {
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
