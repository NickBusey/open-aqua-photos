package main

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"openaquaphotos/framestats"
)

// The shell account can read these sources on the Aqua firmware. Each section
// can be empty, so a missing sensor or file does not hide the other readings.
const statsCommand = `
printf '@uptime\n'
cat /proc/uptime 2>/dev/null
printf '@memory\n'
cat /proc/meminfo 2>/dev/null
printf '@storage\n'
df -k /data 2>/dev/null
printf '@load\n'
cat /proc/loadavg 2>/dev/null
printf '@android\n'
getprop ro.build.version.release 2>/dev/null
printf '@thermal\n'
for zone in /sys/class/thermal/thermal_zone*; do
    if read -r name <"$zone/type" && read -r value <"$zone/temp"; then
        printf '%s\t%s\n' "$name" "$value"
    fi
done 2>/dev/null
printf '@cpu\n'
head -n 1 /proc/stat 2>/dev/null
sleep 1
grep '^cpu' /proc/stat 2>/dev/null
printf '@light\n'
dumpsys -t 2 sensorservice 2>/dev/null | grep -i -A 12 'light: last'
:
`

type FrameStatus struct {
	UptimeSeconds *int64          `json:"uptimeSeconds"`
	CPUPercent    *float64        `json:"cpuPercent"`
	OnlineCores   int             `json:"onlineCores,omitempty"`
	Load1Minute   *float64        `json:"load1Minute"`
	Memory        *Capacity       `json:"memory"`
	Storage       *Capacity       `json:"storage"`
	Temperatures  []Temperature   `json:"temperatures,omitempty"`
	AmbientLux    *float64        `json:"ambientLux"`
	Android       string          `json:"android,omitempty"`
	ManagerURL    string          `json:"managerUrl,omitempty"`
	Build         *managerBuild   `json:"build,omitempty"`
	Update        *managerRelease `json:"update,omitempty"`
	UpdateCurrent bool            `json:"updateCurrent,omitempty"`
	UpdateRunning bool            `json:"updateRunning,omitempty"`
	UpdateMessage string          `json:"updateMessage,omitempty"`
	UpdateError   string          `json:"updateError,omitempty"`
	Error         string          `json:"error,omitempty"`
}

type Capacity = framestats.Capacity

type Temperature = framestats.Temperature

func parseFrameStats(output []byte) FrameStatus {
	sections := make(map[string][]string)
	section := ""
	for _, line := range strings.Split(string(output), "\n") {
		line = strings.TrimSpace(line)
		if name, isHeader := strings.CutPrefix(line, "@"); isHeader {
			section = name
		} else if section != "" && line != "" {
			sections[section] = append(sections[section], line)
		}
	}

	var status FrameStatus
	text := func(name string) string { return strings.Join(sections[name], "\n") }
	if seconds := framestats.FirstNumber(text("uptime")); seconds != nil && *seconds < float64(math.MaxInt64) {
		value := int64(*seconds)
		status.UptimeSeconds = &value
	}
	status.Memory = framestats.Memory(text("memory"))
	status.Storage = parseStorage(sections["storage"])
	status.Load1Minute = framestats.FirstNumber(text("load"))
	if release := sections["android"]; len(release) > 0 {
		status.Android = release[0]
	}
	status.CPUPercent, status.OnlineCores = parseCPU(sections["cpu"])
	status.Temperatures = parseTemperatures(sections["thermal"])
	status.AmbientLux = framestats.AmbientLux(text("light"))
	return status
}

func parseStorage(lines []string) *Capacity {
	for _, line := range lines {
		fields := strings.Fields(line)
		if count := len(fields); count >= 6 && fields[count-1] == "/data" {
			total, totalErr := strconv.ParseInt(fields[count-5], 10, 64)
			used, usedErr := strconv.ParseInt(fields[count-4], 10, 64)
			if totalErr == nil && usedErr == nil && total > 0 && used >= 0 && used <= total {
				return &Capacity{UsedKiB: used, TotalKiB: total}
			}
		}
	}
	return nil
}

// The CPU section holds the aggregate line, then every cpu line one second later.
func parseCPU(lines []string) (*float64, int) {
	second := slices.IndexFunc(lines[min(1, len(lines)):], func(line string) bool {
		return strings.HasPrefix(line, "cpu ")
	}) + 1
	if second <= 0 {
		return nil, 0
	}
	first, firstOK := framestats.ParseCPUTicks(strings.Join(lines[:second], "\n"))
	next, nextOK := framestats.ParseCPUTicks(strings.Join(lines[second:], "\n"))
	if !firstOK || !nextOK {
		return nil, next.Cores
	}
	return framestats.CPUPercent(first, next), next.Cores
}

func parseTemperatures(lines []string) []Temperature {
	var readings []Temperature
	for _, line := range lines {
		if name, raw, ok := strings.Cut(line, "\t"); ok {
			if reading, ok := framestats.ParseTemperature(name, raw); ok {
				readings = append(readings, reading)
			}
		}
	}
	return readings
}
