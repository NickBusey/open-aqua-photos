package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

var validHost = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]*$`)

type FrameService struct {
	inventory     string
	provisioning  string
	updateMu      sync.Mutex
	managerJobs   map[string]managerJob
	managerBuilds map[string]*managerBuild
	stagedMu      sync.Mutex
	staged        *stagedManagerCache
	playbackURLs  sync.Map
	settingsURLs  sync.Map
	uploadMu      sync.Mutex
	uploads       map[string]uploadSelection
	thumbnails    *frameThumbnailCache
}

type Frame struct {
	Name           string `json:"name"`
	Host           string `json:"host"`
	SSHConfig      string `json:"sshConfig,omitempty"`
	APIURL         string `json:"apiUrl,omitempty"`
	APIFallbackURL string `json:"apiFallbackUrl,omitempty"`
	APITokenFile   string `json:"apiTokenFile,omitempty"`
	APICAFile      string `json:"apiCaFile,omitempty"`
}

// List returns the configured frames without opening any SSH connections.
func (s *FrameService) List() ([]Frame, error) {
	data, err := os.ReadFile(s.inventory)
	if errors.Is(err, os.ErrNotExist) {
		return []Frame{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read frame inventory: %w", err)
	}
	frames := []Frame{}
	if err := json.Unmarshal(data, &frames); err != nil {
		return nil, fmt.Errorf("read frame inventory: %w", err)
	}
	hosts := make(map[string]bool, len(frames))
	for i, target := range frames {
		if strings.TrimSpace(target.Name) == "" || !validHost.MatchString(target.Host) {
			return nil, fmt.Errorf("frame %d needs a name and a DNS name, IPv4 address, or SSH alias", i+1)
		}
		if hosts[target.Host] {
			return nil, fmt.Errorf("duplicate SSH host %q", target.Host)
		}
		hosts[target.Host] = true
	}
	return frames, nil
}

// Status reads system statistics for a single configured host.
func (s *FrameService) Status(ctx context.Context, host string) (FrameStatus, error) {
	target, err := s.findFrame(host)
	if err != nil {
		return FrameStatus{}, err
	}
	if target.APIURL != "" {
		status := apiStatus(ctx, target)
		s.updateMu.Lock()
		if status.Error == "" {
			if s.managerBuilds == nil {
				s.managerBuilds = make(map[string]*managerBuild)
			}
			s.managerBuilds[host] = status.Build
		}
		job := s.managerJobs[host]
		s.updateMu.Unlock()
		status.UpdateRunning, status.UpdateMessage, status.UpdateError = job.running, job.message, job.error
		if status.Error == "" && !job.running {
			if release, err := s.stagedManager(); err == nil {
				status.UpdateCurrent = release.matches(status.Build)
				if release.newerThan(status.Build) {
					status.Update = &release
				}
			}
		}
		return status, nil
	}
	return checkFrame(ctx, target), nil
}

func (s *FrameService) findFrame(host string) (Frame, error) {
	frames, err := s.List()
	if err != nil {
		return Frame{}, err
	}
	for _, target := range frames {
		if target.Host == host {
			return target, nil
		}
	}
	return Frame{}, fmt.Errorf("frame %q is absent from the inventory", host)
}

func sshArgs(target Frame) ([]string, error) {
	config := target.SSHConfig
	if config == "" {
		config = os.Getenv("AQUA_SSH_CONFIG")
	}
	if strings.HasPrefix(config, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		config = filepath.Join(home, config[2:])
	}
	if config != "" {
		var err error
		config, err = filepath.Abs(config)
		if err != nil {
			return nil, err
		}
	}
	args := []string{"-o", "StrictHostKeyChecking=yes", "-o", "PreferredAuthentications=publickey", "-o", "ConnectTimeout=8"}
	if config != "" {
		args = append(args, "-F", config)
	}
	return args, nil
}

func checkFrame(ctx context.Context, target Frame) FrameStatus {
	args, err := sshArgs(target)
	if err != nil {
		return FrameStatus{Error: err.Error()}
	}
	args = append(args, "-T", "-o", "BatchMode=yes", "shell@"+target.Host, statsCommand)
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "ssh", args...)
	command.WaitDelay = time.Second
	var stderr bytes.Buffer
	command.Stderr = &stderr
	output, err := command.Output()
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return FrameStatus{Error: "SSH timed out"}
		}
		message := strings.TrimSpace(stderr.String())
		if message == "" {
			message = err.Error()
		}
		return FrameStatus{Error: message}
	}

	return parseFrameStats(output)
}
