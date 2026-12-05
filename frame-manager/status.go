package main

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type capacity struct {
	UsedKiB  int64 `json:"usedKiB"`
	TotalKiB int64 `json:"totalKiB"`
}

type temperature struct {
	Sensor  string  `json:"sensor"`
	Celsius float64 `json:"celsius"`
}

type metrics struct {
	Name          string        `json:"name"`
	APIVersion    int           `json:"apiVersion"`
	Build         buildDetails  `json:"build"`
	UptimeSeconds *int64        `json:"uptimeSeconds"`
	CPUPercent    *float64      `json:"cpuPercent"`
	OnlineCores   int           `json:"onlineCores,omitempty"`
	Load1Minute   *float64      `json:"load1Minute"`
	Memory        *capacity     `json:"memory"`
	Storage       *capacity     `json:"storage"`
	Temperatures  []temperature `json:"temperatures,omitempty"`
	AmbientLux    *float64      `json:"ambientLux"`
	Android       string        `json:"android,omitempty"`
}

func (m *manager) status(w http.ResponseWriter, r *http.Request) {
	status := metrics{
		Name: m.name, APIVersion: 1, Build: m.build,
		Load1Minute: firstNumber("/proc/loadavg"),
		Memory:      memoryUsage(), Temperatures: temperatures(),
	}
	if uptime := firstNumber("/proc/uptime"); uptime != nil {
		seconds := int64(*uptime)
		status.UptimeSeconds = &seconds
	}
	var disk syscall.Statfs_t
	if err := syscall.Statfs(m.root.Name(), &disk); err == nil && disk.Blocks > 0 {
		status.Storage = &capacity{
			UsedKiB:  (int64(disk.Blocks) - int64(disk.Bfree)) * int64(disk.Bsize) / 1024,
			TotalKiB: int64(disk.Blocks) * int64(disk.Bsize) / 1024,
		}
	}
	first := readCPUTicks()
	timer := time.NewTimer(250 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-r.Context().Done():
		return
	case <-timer.C:
	}
	next := readCPUTicks()
	status.OnlineCores = next.cores
	if next.total > first.total && next.idle >= first.idle {
		total, idle := next.total-first.total, next.idle-first.idle
		if idle <= total {
			busy := float64(total-idle) * 100 / float64(total)
			status.CPUPercent = &busy
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2500*time.Millisecond)
	defer cancel()
	if output, err := exec.CommandContext(ctx, "/system/bin/getprop", "ro.build.version.release").Output(); err == nil {
		status.Android = strings.TrimSpace(string(output))
	}
	status.AmbientLux = lightReading(ctx)
	sendJSON(w, status)
}

func firstNumber(filename string) *float64 {
	data, err := os.ReadFile(filename)
	fields := strings.Fields(string(data))
	if err != nil || len(fields) == 0 {
		return nil
	}
	value, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || value < 0 {
		return nil
	}
	return &value
}

func memoryUsage() *capacity {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return nil
	}
	values := map[string]int64{}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 3 && fields[2] == "kB" {
			if value, err := strconv.ParseInt(fields[1], 10, 64); err == nil {
				values[strings.TrimSuffix(fields[0], ":")] = value
			}
		}
	}
	total := values["MemTotal"]
	if total <= 0 {
		return nil
	}
	available, ok := values["MemAvailable"]
	if !ok {
		available = values["MemFree"] + values["Buffers"] + values["Cached"] + values["SReclaimable"] - values["Shmem"]
	}
	return &capacity{UsedKiB: total - min(max(0, available), total), TotalKiB: total}
}

type cpuTicks struct {
	total, idle uint64
	cores       int
}

func readCPUTicks() cpuTicks {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return cpuTicks{}
	}
	var result cpuTicks
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 || !strings.HasPrefix(fields[0], "cpu") {
			break
		}
		if fields[0] != "cpu" {
			result.cores++
			continue
		}
		for i, field := range fields[1:min(9, len(fields))] {
			n, err := strconv.ParseUint(field, 10, 64)
			if err != nil {
				return cpuTicks{}
			}
			result.total += n
			if i == 3 || i == 4 {
				result.idle += n
			}
		}
	}
	return result
}

func temperatures() []temperature {
	zones, _ := filepath.Glob("/sys/class/thermal/thermal_zone*")
	var values []temperature
	for _, zone := range zones {
		name, err := os.ReadFile(filepath.Join(zone, "type"))
		value := firstNumber(filepath.Join(zone, "temp"))
		if err != nil || value == nil {
			continue
		}
		celsius := *value
		if celsius >= 1000 {
			celsius /= 1000
		}
		if celsius <= 150 {
			values = append(values, temperature{Sensor: strings.TrimSpace(string(name)), Celsius: celsius})
		}
	}
	return values
}

func lightReading(ctx context.Context) *float64 {
	output, err := exec.CommandContext(ctx, "/system/bin/dumpsys", "-t", "2", "sensorservice").Output()
	if err != nil {
		return nil
	}
	reading := false
	var last *float64
	for _, line := range strings.Split(string(output), "\n") {
		if strings.Contains(strings.ToLower(line), "light: last") {
			reading = true
			continue
		}
		if reading {
			_, sample, ok := strings.Cut(line, ")")
			value, _, _ := strings.Cut(sample, ",")
			n, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
			reading = ok && err == nil && n >= 0
			if reading {
				last = &n
			}
		}
	}
	return last
}
