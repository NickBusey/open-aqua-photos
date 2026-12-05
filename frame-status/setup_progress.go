package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type SetupProgress struct {
	Output   string `json:"output"`
	Finished bool   `json:"finished"`
	Success  bool   `json:"success"`
}

func (s *SetupService) startSetup(args []string, setupKey string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.run != "" {
		if _, err := os.Stat(filepath.Join(s.run, "exit")); err == nil {
			os.RemoveAll(s.run)
			s.run = ""
		} else {
			return fmt.Errorf("a USB setup is already running")
		}
	}
	run, err := os.MkdirTemp("", "aqua-setup-")
	if err != nil {
		return err
	}
	keyFile := filepath.Join(run, "setup-key")
	if setupKey != "" {
		if err := os.WriteFile(keyFile, []byte(setupKey+"\n"), 0600); err != nil {
			os.RemoveAll(run)
			return err
		}
		args = append([]string{"env", "AQUA_NETBIRD_SETUP_KEY_FILE=" + keyFile}, args[1:]...)
	}
	launch := []string{"bash", "-c", `log=$1
status=$2
key_file=$3
shift 3
umask 077
trap 'result=$?; rm -f -- "$key_file"; printf "%s\n" "$result" > "$status"' EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM
"$@" 2>&1 | tee "$log"
exit "${PIPESTATUS[0]}"`, "aqua-setup", filepath.Join(run, "output"), filepath.Join(run, "exit"), keyFile}
	if err := openTerminal(append(launch, args...)); err != nil {
		os.RemoveAll(run)
		return err
	}
	s.run = run
	return nil
}

// USBSetupProgress returns the tail of the current dashboard installer's output.
func (s *SetupService) USBSetupProgress() (SetupProgress, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var progress SetupProgress
	if s.run == "" {
		return progress, nil
	}
	if status, err := os.ReadFile(filepath.Join(s.run, "exit")); err == nil {
		if code, err := strconv.Atoi(strings.TrimSpace(string(status))); err == nil {
			progress.Finished = true
			progress.Success = code == 0
		}
	} else if !os.IsNotExist(err) {
		return progress, err
	}
	file, err := os.Open(filepath.Join(s.run, "output"))
	if os.IsNotExist(err) {
		return progress, nil
	}
	if err != nil {
		return progress, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return progress, err
	}
	const limit = 8192
	if _, err := file.Seek(max(0, info.Size()-limit), io.SeekStart); err != nil {
		return progress, err
	}
	output, err := io.ReadAll(io.LimitReader(file, limit))
	progress.Output = string(output)
	return progress, err
}
