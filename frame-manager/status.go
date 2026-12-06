package main

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"openaquaphotos/framestats"
)

type metrics struct {
	Name          string                   `json:"name"`
	APIVersion    int                      `json:"apiVersion"`
	Build         buildDetails             `json:"build"`
	UptimeSeconds *int64                   `json:"uptimeSeconds"`
	CPUPercent    *float64                 `json:"cpuPercent"`
	OnlineCores   int                      `json:"onlineCores,omitempty"`
	Load1Minute   *float64                 `json:"load1Minute"`
	Memory        *framestats.Capacity     `json:"memory"`
	Storage       *framestats.Capacity     `json:"storage"`
	Temperatures  []framestats.Temperature `json:"temperatures,omitempty"`
	AmbientLux    *float64                 `json:"ambientLux"`
	Android       string                   `json:"android,omitempty"`
}

func (m *manager) status(w http.ResponseWriter, r *http.Request) {
	status := metrics{
		Name: m.name, APIVersion: 1, Build: m.build,
		Load1Minute: framestats.FirstNumber(readText("/proc/loadavg")),
		Memory:      framestats.Memory(readText("/proc/meminfo")), Temperatures: temperatures(),
	}
	if uptime := framestats.FirstNumber(readText("/proc/uptime")); uptime != nil {
		seconds := int64(*uptime)
		status.UptimeSeconds = &seconds
	}
	status.Storage = albumStorage(m.root.Name())
	first, firstOK := framestats.ParseCPUTicks(readText("/proc/stat"))
	timer := time.NewTimer(250 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-r.Context().Done():
		return
	case <-timer.C:
	}
	next, nextOK := framestats.ParseCPUTicks(readText("/proc/stat"))
	status.OnlineCores = next.Cores
	if firstOK && nextOK {
		status.CPUPercent = framestats.CPUPercent(first, next)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2500*time.Millisecond)
	defer cancel()
	if output, err := exec.CommandContext(ctx, "/system/bin/getprop", "ro.build.version.release").Output(); err == nil {
		status.Android = strings.TrimSpace(string(output))
	}
	status.AmbientLux = lightReading(ctx)
	sendJSON(w, status)
}

func readText(filename string) string {
	data, _ := os.ReadFile(filename)
	return string(data)
}

func temperatures() []framestats.Temperature {
	zones, _ := filepath.Glob("/sys/class/thermal/thermal_zone*")
	var values []framestats.Temperature
	for _, zone := range zones {
		name, nameErr := os.ReadFile(filepath.Join(zone, "type"))
		value, valueErr := os.ReadFile(filepath.Join(zone, "temp"))
		if nameErr != nil || valueErr != nil {
			continue
		}
		if reading, ok := framestats.ParseTemperature(string(name), string(value)); ok {
			values = append(values, reading)
		}
	}
	return values
}

func lightReading(ctx context.Context) *float64 {
	output, err := exec.CommandContext(ctx, "/system/bin/dumpsys", "-t", "2", "sensorservice").Output()
	if err != nil {
		return nil
	}
	return framestats.AmbientLux(string(output))
}
