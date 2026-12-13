package main

import (
	"os"
	"runtime/debug"
	"time"
)

var releaseVersion = "0.1.11"
var releaseBuiltAt string

type buildDetails struct {
	Version    string    `json:"version"`
	Commit     string    `json:"commit,omitempty"`
	BuiltAt    time.Time `json:"builtAt,omitzero"`
	DeployedAt time.Time `json:"deployedAt,omitzero"`
	Dirty      bool      `json:"dirty"`
}

func currentBuild(device bool) buildDetails {
	details := buildDetails{Version: releaseVersion}
	details.BuiltAt, _ = time.Parse(time.RFC3339Nano, releaseBuiltAt)
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			switch setting.Key {
			case "vcs.revision":
				details.Commit = setting.Value
			case "vcs.modified":
				details.Dirty = setting.Value == "true"
			}
		}
	}
	if device {
		if info, err := os.Stat("/proc/self/exe"); err == nil {
			details.DeployedAt = info.ModTime().UTC()
		}
	}
	return details
}
