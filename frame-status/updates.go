package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

type managerBuild struct {
	Version    string    `json:"version"`
	Commit     string    `json:"commit,omitempty"`
	BuiltAt    time.Time `json:"builtAt,omitzero"`
	DeployedAt time.Time `json:"deployedAt,omitzero"`
	Dirty      bool      `json:"dirty"`
}

type managerRelease struct {
	managerBuild
	SHA256 string `json:"sha256"`
}

func (r managerRelease) matches(build *managerBuild) bool {
	return build != nil && build.Version == r.Version && build.Commit == r.Commit && build.BuiltAt.Equal(r.BuiltAt)
}

type managerJob struct {
	running bool
	message string
	error   string
}

func numericVersion(version string) []uint64 {
	parts := strings.Split(version, ".")
	if len(parts) != 3 {
		return nil
	}
	values := make([]uint64, 3)
	for i, part := range parts {
		number, err := strconv.ParseUint(part, 10, 64)
		if err != nil {
			return nil
		}
		values[i] = number
	}
	return values
}

func (r managerRelease) newerThan(current *managerBuild) bool {
	if current == nil {
		return true
	}
	if version := numericVersion(current.Version); version != nil {
		switch slices.Compare(numericVersion(r.Version), version) {
		case -1:
			return false
		case 1:
			return true
		}
	}
	return r.BuiltAt.After(current.BuiltAt)
}

type stagedManagerCache struct {
	key     [2]fileStamp
	release managerRelease
	err     error
}

type fileStamp struct {
	size    int64
	modTime time.Time
}

func stampFile(name string) (fileStamp, error) {
	info, err := os.Stat(name)
	if err != nil {
		return fileStamp{}, err
	}
	return fileStamp{info.Size(), info.ModTime()}, nil
}

// stagedManager reports the verified staged build, rehashing it only when the staged files change.
func (s *FrameService) stagedManager() (managerRelease, error) {
	if s.provisioning == "" {
		return managerRelease{}, os.ErrNotExist
	}
	directory := filepath.Join(s.provisioning, "..", "frame-manager", "bin")
	details, binary := filepath.Join(directory, "release.json"), filepath.Join(directory, "aqua-frame-manager")
	var key [2]fileStamp
	var err error
	if key[0], err = stampFile(details); err != nil {
		return managerRelease{}, err
	}
	if key[1], err = stampFile(binary); err != nil {
		return managerRelease{}, err
	}
	s.stagedMu.Lock()
	defer s.stagedMu.Unlock()
	if s.staged == nil || s.staged.key != key {
		release, err := verifyStagedManager(details, binary)
		s.staged = &stagedManagerCache{key: key, release: release, err: err}
	}
	return s.staged.release, s.staged.err
}

func verifyStagedManager(details, binary string) (managerRelease, error) {
	var release managerRelease
	data, err := os.ReadFile(details)
	if err != nil {
		return release, err
	}
	if err := json.Unmarshal(data, &release); err != nil {
		return release, err
	}
	commit, err := hex.DecodeString(release.Commit)
	if err != nil || len(commit) != 20 || release.BuiltAt.IsZero() || numericVersion(release.Version) == nil {
		return release, fmt.Errorf("invalid staged manager build details")
	}
	file, err := os.Open(binary)
	if err != nil {
		return release, err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return release, err
	}
	if hex.EncodeToString(hash.Sum(nil)) != release.SHA256 {
		return release, fmt.Errorf("the staged manager does not match its checksum")
	}
	return release, nil
}

// UpdateManager activates a staged build on a configured frame using its pinned SSH profile.
func (s *FrameService) UpdateManager(host, checksum string) error {
	frame, err := s.findFrame(host)
	if err != nil {
		return err
	}
	if frame.APIURL == "" {
		return fmt.Errorf("this frame has no configured management API")
	}
	release, err := s.stagedManager()
	if err != nil || release.SHA256 != checksum {
		return fmt.Errorf("the staged update changed or is no longer available")
	}
	s.updateMu.Lock()
	current, known := s.managerBuilds[host]
	if !known || !release.newerThan(current) {
		s.updateMu.Unlock()
		return fmt.Errorf("the staged release is no longer offered for this frame")
	}
	if s.managerJobs[host].running {
		s.updateMu.Unlock()
		return fmt.Errorf("an update is already running for this frame")
	}
	if s.managerJobs == nil {
		s.managerJobs = make(map[string]managerJob)
	}
	s.managerJobs[host] = managerJob{running: true}
	s.updateMu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
		defer cancel()
		job := managerJob{message: "Manager update installed."}
		if err := s.installManager(ctx, frame, release); err != nil {
			job = managerJob{error: err.Error()}
		}
		s.updateMu.Lock()
		s.managerJobs[host] = job
		s.updateMu.Unlock()
	}()
	return nil
}

func (s *FrameService) installManager(ctx context.Context, frame Frame, release managerRelease) error {
	installer := filepath.Join(s.provisioning, "install-frame-manager.py")
	args := []string{installer, frame.Host, "--update-checksum", release.SHA256}
	if frame.SSHConfig != "" {
		args = append(args, "--ssh-config", frame.SSHConfig)
	}
	if local, peer := frameLANRoute(frame.APIURL); local != "" {
		args = append(args, "--local-transfer", local, "--peer-wifi-ip", peer)
	}
	command := exec.CommandContext(ctx, "python3", args...)
	if output, err := command.CombinedOutput(); err != nil {
		return fmt.Errorf("install frame manager: %s (%w)", strings.TrimSpace(string(output)), err)
	}

	deadline, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	for {
		status := apiStatus(deadline, frame)
		if release.matches(status.Build) {
			return nil
		}
		select {
		case <-deadline.Done():
			return fmt.Errorf("the installer finished, but the frame API could not confirm the new build")
		case <-time.After(2 * time.Second):
		}
	}
}

func frameLANRoute(address string) (string, string) {
	base, err := url.Parse(address)
	if err != nil {
		return "", ""
	}
	peer := net.ParseIP(base.Hostname())
	if peer == nil || peer.To4() == nil || !peer.IsPrivate() {
		return "", ""
	}
	connection, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: peer, Port: 8787})
	if err != nil {
		return "", ""
	}
	defer connection.Close()
	local := connection.LocalAddr().(*net.UDPAddr).IP
	if local.IsPrivate() {
		return local.String(), peer.String()
	}
	return "", ""
}
