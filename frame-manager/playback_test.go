package main

import (
	"encoding/json"
	"testing"
)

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
