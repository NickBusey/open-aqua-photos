package main

import "testing"

func TestParseAquaStats(t *testing.T) {
	stats := parseFrameStats([]byte(`@uptime
1491.23 1466.46
@memory
MemTotal:       2019376 kB
MemFree:         552416 kB
Buffers:           7636 kB
Cached:          663440 kB
Shmem:             3132 kB
SReclaimable:    143092 kB
@storage
Filesystem           1K-blocks   Used Available Use% Mounted on
/dev/block/mmcblk0p1  11395332 971280 10407668   9% /data
@thermal
cpu_thermal_zone	37
gpu_thermal_zone	38000
@cpu
cpu 0 0 0 100 20 0 0 0 0 0
cpu 60 0 0 130 30 0 0 0 60 0
cpu0 30 0 0 65 10 0 0 0 30 0
cpu1 30 0 0 65 20 0 0 0 30 0
@load
2.55 2.74 2.27 2/589 31952
@android
7.1.2
@light
LTR-C216R-14 sensor LIGHT: last 2 events
9 (ts=1796456442.199, wall=00:40:42.199) 553.00, 0.00, 0.00,
10 (ts=1796456442.310833931, wall=00:40:42.310) 547.00, 0.00, 0.00,
Other sensor: last 1 events
1 (ts=1.0, wall=00:00:01.000) 99.00, 0.00, 0.00,
`))
	if stats.UptimeSeconds == nil || *stats.UptimeSeconds != 1491 {
		t.Fatalf("uptime = %v", stats.UptimeSeconds)
	}
	if stats.Memory == nil || *stats.Memory != (Capacity{UsedKiB: 655924, TotalKiB: 2019376}) {
		t.Fatalf("memory = %+v", stats.Memory)
	}
	if stats.Storage == nil || *stats.Storage != (Capacity{UsedKiB: 971280, TotalKiB: 11395332}) {
		t.Fatalf("storage = %+v", stats.Storage)
	}
	if stats.CPUPercent == nil || *stats.CPUPercent != 60 || stats.OnlineCores != 2 {
		t.Fatalf("CPU = %v, cores = %d", stats.CPUPercent, stats.OnlineCores)
	}
	if stats.Load1Minute == nil || *stats.Load1Minute != 2.55 || stats.Android != "7.1.2" {
		t.Fatalf("load = %v, Android = %q", stats.Load1Minute, stats.Android)
	}
	if len(stats.Temperatures) != 2 || stats.Temperatures[0].Celsius != 37 || stats.Temperatures[1].Celsius != 38 {
		t.Fatalf("temperatures = %+v", stats.Temperatures)
	}
	if stats.AmbientLux == nil || *stats.AmbientLux != 547 {
		t.Fatalf("ambient light = %v", stats.AmbientLux)
	}
}

func TestParseMissingAndZeroReadings(t *testing.T) {
	stats := parseFrameStats([]byte(`@memory
MemTotal: 2000 kB
MemAvailable: 800 kB
MemFree: 10 kB
@storage
/dev/block/something 100 50 25 50% /system
@cpu
cpu 0 0 0 100
cpu 0 0 0 120
@light
LTR-C216R-14 sensor LIGHT: last 1 events
1 (ts=1.0, wall=00:00:01.000) 0.00, 0.00, 0.00,
`))
	if stats.UptimeSeconds != nil || stats.Storage != nil || len(stats.Temperatures) != 0 {
		t.Fatalf("missing metrics should be omitted: %+v", stats)
	}
	if stats.CPUPercent == nil || *stats.CPUPercent != 0 || stats.AmbientLux == nil || *stats.AmbientLux != 0 {
		t.Fatalf("zero metrics should be recorded: %+v", stats)
	}
	if stats.Memory == nil || stats.Memory.UsedKiB != 1200 {
		t.Fatalf("memory = %+v", stats.Memory)
	}
}
