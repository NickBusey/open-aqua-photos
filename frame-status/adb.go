package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

const platformToolsVersion = "37.0.3"

func adbPath(ctx context.Context) (string, error) {
	if configured := os.Getenv("AQUA_ADB"); configured != "" {
		path, err := exec.LookPath(configured)
		if err != nil {
			return "", fmt.Errorf("use AQUA_ADB: %w", err)
		}
		return filepath.Abs(path)
	}
	if adb, err := exec.LookPath("adb"); err == nil {
		return adb, nil
	}
	sdkRoots := []string{os.Getenv("ANDROID_HOME"), os.Getenv("ANDROID_SDK_ROOT")}
	if home, err := os.UserHomeDir(); err == nil {
		sdkRoots = append(sdkRoots, filepath.Join(home, "Library", "Android", "sdk"), filepath.Join(home, "Android", "Sdk"))
	}
	for _, root := range sdkRoots {
		if root == "" {
			continue
		}
		if adb, err := exec.LookPath(filepath.Join(root, "platform-tools", "adb")); err == nil {
			return filepath.Abs(adb)
		}
	}

	var checksum string
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "darwin/arm64", "darwin/amd64":
		checksum = "df21339b9371fef9b19264404338dc686f59a88a1dce634b963da344909001d6"
	case "linux/amd64":
		checksum = "214548146cadb2ca3508143d8a1d4be4c59de5bb837253e3ede89ed74cf450d1"
	default:
		return "", fmt.Errorf("automatic ADB download is unavailable for %s/%s. Use a system ADB or set AQUA_ADB", runtime.GOOS, runtime.GOARCH)
	}

	cache, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("find the ADB cache: %w", err)
	}
	release := "platform-tools_r" + platformToolsVersion + "-" + runtime.GOOS
	directory := filepath.Join(cache, "open-aqua-photos", release)
	url := "https://dl.google.com/android/repository/" + release + ".zip"
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	adb, err := installADB(ctx, directory, url, checksum)
	if err != nil {
		return "", fmt.Errorf("prepare ADB for USB setup: %w", err)
	}
	return adb, nil
}

func installADB(ctx context.Context, directory, url, checksum string) (string, error) {
	target := filepath.Join(directory, "adb")
	if adb, err := exec.LookPath(target); err == nil {
		return adb, nil
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Platform Tools download returned %s", response.Status)
	}
	const maxArchiveSize = 32 << 20
	data, err := io.ReadAll(io.LimitReader(response.Body, maxArchiveSize+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxArchiveSize || fmt.Sprintf("%x", sha256.Sum256(data)) != checksum {
		return "", fmt.Errorf("Platform Tools download failed checksum verification")
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", err
	}
	parent := filepath.Dir(directory)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return "", err
	}
	staging, err := os.MkdirTemp(parent, ".adb-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(staging)
	for _, name := range []string{"adb", "NOTICE.txt"} {
		content, err := fs.ReadFile(archive, "platform-tools/"+name)
		if err != nil {
			return "", err
		}
		mode := os.FileMode(0600)
		if name == "adb" {
			mode = 0700
		}
		if err := os.WriteFile(filepath.Join(staging, name), content, mode); err != nil {
			return "", err
		}
	}
	// Publish the completed directory so concurrent scans cannot see a partial install.
	if err := os.Rename(staging, directory); err != nil {
		if _, lookupErr := exec.LookPath(target); lookupErr != nil {
			return "", err
		}
	}
	return target, nil
}
