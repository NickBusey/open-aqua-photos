package main

import (
	"math"
	"regexp"
	"strconv"
	"strings"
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

type Capacity struct {
	UsedKiB  int64 `json:"usedKiB"`
	TotalKiB int64 `json:"totalKiB"`
}

type Temperature struct {
	Sensor  string  `json:"sensor"`
	Celsius float64 `json:"celsius"`
}

var lightSample = regexp.MustCompile(`^[0-9]+\s+\(ts=[^)]*\)\s+([0-9]+(?:\.[0-9]+)?),`)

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
	if seconds := firstNumber(sections["uptime"]); seconds != nil && *seconds < float64(math.MaxInt64) {
		value := int64(*seconds)
		status.UptimeSeconds = &value
	}
	status.Memory = parseMemory(sections["memory"])
	status.Storage = parseStorage(sections["storage"])
	status.Load1Minute = firstNumber(sections["load"])
	if release := sections["android"]; len(release) > 0 {
		status.Android = release[0]
	}
	status.CPUPercent, status.OnlineCores = parseCPU(sections["cpu"])
	status.Temperatures = parseTemperatures(sections["thermal"])
	status.AmbientLux = parseLight(sections["light"])
	return status
}

func parseLight(lines []string) *float64 {
	var value *float64
	reading := false
	for _, line := range lines {
		if strings.Contains(strings.ToLower(line), "light: last") {
			reading = true
			continue
		}
		if !reading {
			continue
		}
		match := lightSample.FindStringSubmatch(line)
		if match == nil {
			reading = false
			continue
		}
		value = firstNumber(match[1:])
	}
	return value
}

func firstNumber(lines []string) *float64 {
	if len(lines) == 0 {
		return nil
	}
	fields := strings.Fields(lines[0])
	if len(fields) == 0 {
		return nil
	}
	n, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 {
		return nil
	}
	return &n
}

func parseMemory(lines []string) *Capacity {
	kib := make(map[string]int64)
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) == 3 && fields[2] == "kB" {
			if value, err := strconv.ParseInt(fields[1], 10, 64); err == nil && value >= 0 {
				kib[strings.TrimSuffix(fields[0], ":")] = value
			}
		}
	}
	total := kib["MemTotal"]
	if total <= 0 {
		return nil
	}
	available, ok := kib["MemAvailable"]
	if !ok {
		// The stock Aqua kernel lacks MemAvailable. Count reclaimable cache
		// toward available space and subtract shared memory counted in Cached.
		free, hasFree := kib["MemFree"]
		if !hasFree {
			return nil
		}
		available = free + kib["Buffers"] + kib["Cached"] + kib["SReclaimable"] - kib["Shmem"]
	}
	return &Capacity{UsedKiB: total - min(max(available, 0), total), TotalKiB: total}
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

func parseCPU(lines []string) (*float64, int) {
	type ticks struct{ total, idle uint64 }
	var samples []ticks
	cores := 0
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		if fields[0] != "cpu" {
			if suffix, ok := strings.CutPrefix(fields[0], "cpu"); ok {
				if _, err := strconv.ParseUint(suffix, 10, 32); err == nil {
					cores++
				}
			}
			continue
		}
		values, valid := ticks{}, true
		// Guest time is already included in the user and nice counters.
		for index, raw := range fields[1:min(len(fields), 9)] {
			value, err := strconv.ParseUint(raw, 10, 64)
			if err != nil {
				valid = false
				break
			}
			values.total += value
			if index == 3 || index == 4 {
				values.idle += value
			}
		}
		if valid {
			samples = append(samples, values)
		}
	}
	if len(samples) != 2 || samples[1].total <= samples[0].total || samples[1].idle < samples[0].idle {
		return nil, cores
	}
	total := samples[1].total - samples[0].total
	idle := samples[1].idle - samples[0].idle
	if idle > total {
		return nil, cores
	}
	percent := 100 * float64(total-idle) / float64(total)
	return &percent, cores
}

func parseTemperatures(lines []string) []Temperature {
	var readings []Temperature
	for _, line := range lines {
		name, raw, ok := strings.Cut(line, "\t")
		if !ok || name == "" {
			continue
		}
		value, err := strconv.ParseFloat(raw, 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
			continue
		}
		// The stock Aqua driver reports whole degrees. Standard Linux thermal
		// zones report millidegrees.
		if math.Abs(value) >= 1000 {
			value /= 1000
		}
		if value >= -50 && value <= 150 {
			readings = append(readings, Temperature{Sensor: name, Celsius: value})
		}
	}
	return readings
}
