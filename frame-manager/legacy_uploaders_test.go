package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLegacyUploaderBackfillKeepsExistingCredits(t *testing.T) {
	data := `Row: 0 _data=/storage/emulated/0/CloudAlbum/cloud/one.jpg, description={"sender_id":7,"sender_name":"Old name","sender_nickname":"Ava"}
Row: 1 _data=/storage/emulated/0/CloudAlbum/cloud/invalid.jpg, description={"sender_id":0,"sender_name":"Unknown"}
Row: 2 _data=/storage/emulated/0/CloudAlbum/cloud/conflict.jpg, description={"sender_id":7,"sender_name":"Ava"}
Row: 3 _data=/storage/emulated/0/CloudAlbum/cloud/conflict.jpg, description={"sender_id":9,"sender_name":"Cal"}
Row: 4 _data=/storage/emulated/0/CloudAlbum/cloud/../outside.jpg, description={"sender_id":9,"sender_name":"Cal"}
`
	credits, err := legacyUploaders(strings.NewReader(data))
	if err != nil || len(credits) != 1 || credits["cloud/one.jpg"] != "Ava" {
		t.Fatalf("legacy credits = %v, %v", credits, err)
	}
	sourceDir, destDir := t.TempDir(), t.TempDir()
	source, err := os.OpenRoot(sourceDir)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	root, err := os.OpenRoot(destDir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	const original = "cloud/one.jpg"
	const imported = "CloudPhotoFrame/sender-folder/one.jpg"
	for _, file := range []string{filepath.Join(sourceDir, original), filepath.Join(destDir, imported)} {
		if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("photo"), 0644); err != nil {
			t.Fatal(err)
		}
		when := time.Unix(1700000000, 0)
		if err := os.Chtimes(file, when, when); err != nil {
			t.Fatal(err)
		}
	}
	m := manager{root: root}
	candidates := m.importedCopies()["one.jpg"]
	if len(candidates) != 1 || candidates[0] != imported {
		t.Fatalf("grouped import candidates = %v", candidates)
	}
	changedTime := time.Unix(1700000200, 0)
	if err := os.Chtimes(filepath.Join(destDir, imported), changedTime, changedTime); err != nil {
		t.Fatal(err)
	}
	if changed, err := m.creditLegacyPhoto(source, original, imported, credits[original]); err != nil || !changed {
		t.Fatalf("credit legacy photo = %t, %v", changed, err)
	}
	if changed, err := m.creditLegacyPhoto(source, original, imported, "Cal"); err != nil || changed {
		t.Fatalf("credit was overwritten: %t, %v", changed, err)
	}
	var info struct{ Uploader string }
	bytes, err := root.ReadFile(photoInfoPath(imported))
	if err != nil || json.Unmarshal(bytes, &info) != nil || info.Uploader != "Ava" {
		t.Fatalf("recorded uploader = %s, %v", bytes, err)
	}
}
