package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

var usbSerial = regexp.MustCompile(`^[a-zA-Z0-9_.-]+$`)
var netBirdSetupKey = regexp.MustCompile(`^[a-zA-Z0-9_-]{20,128}$`)

type SetupService struct {
	directory string
	inventory string
	mu        sync.Mutex
	run       string
}

type USBFrame struct {
	Serial      string `json:"serial"`
	Ready       bool   `json:"ready"`
	Detail      string `json:"detail"`
	WiFiMissing bool   `json:"wifiMissing"`
}

type SetupOptions struct {
	Serial        string `json:"serial"`
	FrameName     string `json:"frameName"`
	ManagementURL string `json:"managementURL"`
	APK           string `json:"apk"`
	SSHKey        string `json:"sshKey"`
	SetupKey      string `json:"setupKey"`
	RepairStock   bool   `json:"repairStock"`
	VNC           bool   `json:"vnc"`
	MakeHome      bool   `json:"makeHome"`
}

func (s *SetupService) script() (string, error) {
	script := filepath.Join(s.directory, "deploy.sh")
	if _, err := os.Stat(script); err != nil {
		return "", fmt.Errorf("find the USB installer: %w", err)
	}
	return script, nil
}

// USBFrames lists USB devices and runs the installer's read-only preflight.
func (s *SetupService) USBFrames(ctx context.Context) ([]USBFrame, error) {
	script, err := s.script()
	if err != nil {
		return nil, err
	}
	adb, err := adbPath(ctx)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var args []string
	if port := os.Getenv("AQUA_ADB_PORT"); port != "" {
		args = append(args, "-P", port)
	}
	output, err := exec.CommandContext(ctx, adb, append(args, "devices", "-l")...).Output()
	if err != nil {
		return nil, fmt.Errorf("list USB devices: %w", err)
	}
	frames := []USBFrame{}
	for _, line := range strings.Split(string(output), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 || !usbSerial.MatchString(fields[0]) {
			continue
		}
		usb, supported := false, true
		for _, field := range fields[2:] {
			usb = usb || strings.HasPrefix(field, "usb:")
			if model, ok := strings.CutPrefix(field, "model:"); ok {
				supported = strings.ReplaceAll(model, "_", " ") == "Modern 10 Aqua"
			}
		}
		if !usb || !supported {
			continue
		}
		frame := USBFrame{Serial: fields[0], Detail: "ADB " + fields[1]}
		if fields[1] == "device" {
			frame.Detail, err = preflight(ctx, adb, script, frame.Serial)
			frame.Ready = err == nil
			if frame.Ready {
				dns, err := exec.CommandContext(ctx, adb, append(args, "-s", frame.Serial, "shell", "getprop", "net.dns1")...).Output()
				frame.WiFiMissing = err == nil && strings.TrimSpace(string(dns)) == ""
			}
		}
		frames = append(frames, frame)
	}
	return frames, nil
}

func preflight(ctx context.Context, adb, script, serial string) (string, error) {
	cmd := exec.CommandContext(ctx, "bash", script, "--check", "--serial", serial)
	cmd.Env = append(os.Environ(), "AQUA_ADB="+adb)
	output, err := cmd.CombinedOutput()
	message := strings.TrimSpace(string(output))
	if message == "" && err != nil {
		message = err.Error()
	}
	return message, err
}

// OpenInstaller repeats preflight before opening an interactive USB install.
func (s *SetupService) OpenInstaller(ctx context.Context, setup SetupOptions) error {
	if !usbSerial.MatchString(setup.Serial) {
		return fmt.Errorf("select an attached USB frame")
	}
	if strings.TrimSpace(setup.FrameName) == "" {
		return fmt.Errorf("enter a frame name")
	}
	setupKey := strings.TrimSpace(setup.SetupKey)
	if setupKey != "" && !netBirdSetupKey.MatchString(setupKey) {
		return fmt.Errorf("enter a valid NetBird setup key")
	}
	script, err := s.script()
	if err != nil {
		return err
	}
	adb, err := adbPath(ctx)
	if err != nil {
		return err
	}
	check, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if message, err := preflight(check, adb, script, setup.Serial); err != nil {
		return fmt.Errorf("%s", message)
	}

	args := []string{"env", "AQUA_ADB=" + adb, "AQUA_ADB_PORT=" + os.Getenv("AQUA_ADB_PORT"), "AQUA_DEPLOY_INVENTORY=" + s.inventory}
	for _, key := range []string{
		"PATH", "AQUA_MANAGEMENT_URL", "AQUA_NETBIRD", "AQUA_VENDOR_ZIP",
		"AQUA_NETBIRD_SETUP_KEY_FILE", "AQUA_VNC_APK", "XDG_CACHE_HOME", "XDG_STATE_HOME",
		"JAVA_HOME", "ANDROID_JAR", "ANDROID_BUILD_TOOLS", "AQUA_KEYSTORE", "AQUA_KEY_PASS_FILE",
	} {
		if key == "AQUA_NETBIRD_SETUP_KEY_FILE" && setupKey != "" {
			continue
		}
		if value, ok := os.LookupEnv(key); ok {
			args = append(args, key+"="+value)
		}
	}
	args = append(args, "bash", script, "--serial", setup.Serial, "--browser-enrollment", "--install-manager")
	for _, option := range [][2]string{
		{"--frame-name", setup.FrameName}, {"--management-url", setup.ManagementURL},
		{"--apk", setup.APK}, {"--ssh-key", setup.SSHKey},
	} {
		if value := strings.TrimSpace(option[1]); value != "" {
			args = append(args, option[0], value)
		}
	}
	if setup.RepairStock {
		args = append(args, "--repair-stock")
	}
	if setup.VNC {
		args = append(args, "--vnc")
	}
	if setup.MakeHome {
		args = append(args, "--make-home")
	}
	return s.startSetup(args, setupKey)
}

func (s *FrameService) OpenSSH(host string) error {
	frame, err := s.findFrame(host)
	if err != nil {
		return err
	}
	args, err := sshArgs(frame)
	if err != nil {
		return err
	}
	return openTerminal(append(append([]string{"ssh", "-t"}, args...), "shell@"+frame.Host))
}
