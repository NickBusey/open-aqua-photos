package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var usbSerial = regexp.MustCompile(`^[a-zA-Z0-9_.-]+$`)

type SetupService struct {
	directory string
	inventory string
}

type USBFrame struct {
	Serial string `json:"serial"`
	Ready  bool   `json:"ready"`
	Detail string `json:"detail"`
}

type SetupOptions struct {
	Serial        string `json:"serial"`
	FrameName     string `json:"frameName"`
	ManagementURL string `json:"managementURL"`
	APK           string `json:"apk"`
	SSHKey        string `json:"sshKey"`
	RepairStock   bool   `json:"repairStock"`
	VNC           bool   `json:"vnc"`
	MakeHome      bool   `json:"makeHome"`
}

func adbPath() (string, error) {
	if configured := os.Getenv("AQUA_ADB"); configured != "" {
		path, err := exec.LookPath(configured)
		if err != nil {
			return "", err
		}
		return filepath.Abs(path)
	}
	if adb, err := exec.LookPath("adb"); err == nil {
		return adb, nil
	}
	home, _ := os.UserHomeDir()
	for _, root := range []string{os.Getenv("ANDROID_HOME"), os.Getenv("ANDROID_SDK_ROOT"), filepath.Join(home, "Library", "Android", "sdk")} {
		if root == "" {
			continue
		}
		if adb, err := exec.LookPath(filepath.Join(root, "platform-tools", "adb")); err == nil {
			return adb, nil
		}
	}
	return "", fmt.Errorf("install Android Platform Tools or set AQUA_ADB")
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
	adb, err := adbPath()
	if err != nil {
		return nil, err
	}
	script, err := s.script()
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
	script, err := s.script()
	if err != nil {
		return err
	}
	adb, err := adbPath()
	if err != nil {
		return err
	}
	check, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if message, err := preflight(check, adb, script, setup.Serial); err != nil {
		return fmt.Errorf("%s", message)
	}

	args := []string{"env", "AQUA_ADB=" + adb, "AQUA_DEPLOY_INVENTORY=" + s.inventory}
	for _, key := range []string{
		"PATH", "AQUA_ADB_PORT", "AQUA_MANAGEMENT_URL", "AQUA_NETBIRD", "AQUA_VENDOR_ZIP",
		"JAVA_HOME", "ANDROID_JAR", "ANDROID_BUILD_TOOLS", "AQUA_KEYSTORE", "AQUA_KEY_PASS_FILE",
	} {
		if value, ok := os.LookupEnv(key); ok {
			args = append(args, key+"="+value)
		}
	}
	args = append(args, "bash", script, "--serial", setup.Serial)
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
	return openTerminal(args)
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
