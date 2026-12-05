package main

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// OpenVNC opens the frame in an external VNC viewer over its configured NetBird host.
func (s *FrameService) OpenVNC(ctx context.Context, host string) error {
	frame, err := s.findFrame(host)
	if err != nil {
		return err
	}
	args, err := sshArgs(frame)
	if err != nil {
		return err
	}
	resolve, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	output, err := exec.CommandContext(resolve, "ssh", append(args, "-G", "shell@"+frame.Host)...).Output()
	if err != nil {
		return fmt.Errorf("resolve the frame’s VNC address from its SSH profile: %w", err)
	}
	hostname := ""
	for line := range strings.SplitSeq(string(output), "\n") {
		if value, ok := strings.CutPrefix(line, "hostname "); ok {
			hostname = strings.TrimSpace(value)
			break
		}
	}
	if !validHost.MatchString(hostname) && net.ParseIP(hostname) == nil {
		return fmt.Errorf("the frame’s SSH profile has no valid VNC hostname")
	}
	target := url.URL{Scheme: "vnc", Host: net.JoinHostPort(hostname, "5900")}
	var viewer *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		viewer = exec.CommandContext(ctx, "/usr/bin/open", "-a", "Screen Sharing", target.String())
	case "linux":
		viewer = exec.CommandContext(ctx, "xdg-open", target.String())
	default:
		return fmt.Errorf("opening a VNC viewer is supported on macOS and Linux")
	}
	if output, err := viewer.CombinedOutput(); err != nil {
		return fmt.Errorf("open the VNC viewer for %s: %w %s", frame.Name, err, strings.TrimSpace(string(output)))
	}
	return nil
}
