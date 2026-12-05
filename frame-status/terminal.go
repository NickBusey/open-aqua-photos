package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func openTerminal(args []string) error {
	switch runtime.GOOS {
	case "darwin":
		return openMacTerminal(args)
	case "linux":
		terminal, err := exec.LookPath("x-terminal-emulator")
		if err != nil {
			return fmt.Errorf("install a terminal that provides x-terminal-emulator: %w", err)
		}
		cmd := exec.Command(terminal, append([]string{"-e"}, args...)...)
		if err := cmd.Start(); err != nil {
			return err
		}
		go cmd.Wait()
		return nil
	default:
		return fmt.Errorf("external terminals are supported on macOS and Linux")
	}
}

func openMacTerminal(args []string) error {
	directory, err := os.MkdirTemp("", "aqua-terminal-*")
	if err != nil {
		return err
	}
	file := filepath.Join(directory, "Aqua Frame.command")
	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = "'" + strings.ReplaceAll(arg, "'", "'\"'\"'") + "'"
	}
	script := "#!/bin/bash\n/bin/rm -f -- \"$0\"\n/bin/rmdir -- \"$(dirname -- \"$0\")\"\n" +
		strings.Join(quoted, " ") + "\n"
	if err := os.WriteFile(file, []byte(script), 0700); err != nil {
		os.RemoveAll(directory)
		return err
	}
	if output, err := exec.Command("open", "-a", "Terminal", file).CombinedOutput(); err != nil {
		os.RemoveAll(directory)
		return fmt.Errorf("open Terminal: %w %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}
