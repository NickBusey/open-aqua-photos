// Package framestats parses the Linux and Android readings that describe a frame's health. The
// manager reads them on the frame and the desktop app reads them over SSH, so both report the
// same values for the same frame.
package framestats

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

type Capacity struct {
	UsedKiB  int64 `json:"usedKiB"`
	TotalKiB int64 `json:"totalKiB"`
}

type Temperature struct {
	Sensor  string  `json:"sensor"`
	Celsius float64 `json:"celsius"`
}

// FirstNumber parses the first field of text, such as /proc/uptime or /proc/loadavg.
func FirstNumber(text string) *float64 {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return nil
	}
	n, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 {
		return nil
	}
	return &n
}

// Memory parses /proc/meminfo.
func Memory(meminfo string) *Capacity {
	kib := make(map[string]int64)
	for line := range strings.SplitSeq(meminfo, "\n") {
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

type CPUTicks struct {
	Total, Idle uint64
	Cores       int
}

// ParseCPUTicks reads the aggregate cpu line of /proc/stat and counts the per-core lines.
func ParseCPUTicks(stat string) (CPUTicks, bool) {
	var ticks CPUTicks
	found := false
	for line := range strings.SplitSeq(stat, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		if fields[0] != "cpu" {
			if suffix, ok := strings.CutPrefix(fields[0], "cpu"); ok {
				if _, err := strconv.ParseUint(suffix, 10, 32); err == nil {
					ticks.Cores++
				}
			}
			continue
		}
		if found {
			continue
		}
		// Guest time is already included in the user and nice counters.
		for index, raw := range fields[1:min(len(fields), 9)] {
			value, err := strconv.ParseUint(raw, 10, 64)
			if err != nil {
				return CPUTicks{}, false
			}
			ticks.Total += value
			if index == 3 || index == 4 {
				ticks.Idle += value
			}
		}
		found = true
	}
	return ticks, found
}

// CPUPercent reports how busy the CPU was between two samples.
func CPUPercent(first, next CPUTicks) *float64 {
	if next.Total <= first.Total || next.Idle < first.Idle {
		return nil
	}
	total, idle := next.Total-first.Total, next.Idle-first.Idle
	if idle > total {
		return nil
	}
	percent := 100 * float64(total-idle) / float64(total)
	return &percent
}

// ParseTemperature reads a thermal zone's type and temp values.
func ParseTemperature(sensor, raw string) (Temperature, bool) {
	sensor = strings.TrimSpace(sensor)
	value, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if sensor == "" || err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return Temperature{}, false
	}
	// The stock Aqua driver reports whole degrees. Standard Linux thermal
	// zones report millidegrees.
	if math.Abs(value) >= 1000 {
		value /= 1000
	}
	if value < -50 || value > 150 {
		return Temperature{}, false
	}
	return Temperature{Sensor: sensor, Celsius: value}, true
}

var lightSample = regexp.MustCompile(`^[0-9]+\s+\(ts=[^)]*\)\s+([0-9]+(?:\.[0-9]+)?),`)

// AmbientLux reads the latest light sensor event from dumpsys sensorservice.
func AmbientLux(sensorservice string) *float64 {
	var value *float64
	reading := false
	for line := range strings.SplitSeq(sensorservice, "\n") {
		line = strings.TrimSpace(line)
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
		value = FirstNumber(match[1])
	}
	return value
}
