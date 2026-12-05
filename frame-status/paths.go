package main

import (
	"os"
	"path/filepath"
)

// appPaths finds the checkout for both a built binary and go run. The
// checkout identifies the inventory to use when launched from Finder or a shell.
func appPaths(executable, workingDirectory string) (inventory, provisioning string) {
	executableDir := filepath.Dir(executable)
	if resolved, err := filepath.EvalSymlinks(executable); err == nil {
		executableDir = filepath.Dir(resolved)
	}
	for _, start := range []string{executableDir, workingDirectory} {
		for dir := start; ; dir = filepath.Dir(dir) {
			installer := filepath.Join(dir, "provisioning", "deploy.sh")
			appDir := filepath.Join(dir, "frame-status")
			if info, err := os.Stat(installer); err == nil && info.Mode().IsRegular() {
				if info, err := os.Stat(appDir); err == nil && info.IsDir() {
					return filepath.Join(appDir, "frames.json"), filepath.Dir(installer)
				}
			}
			if filepath.Dir(dir) == dir {
				break
			}
		}
	}
	return filepath.Join(executableDir, "frames.json"), filepath.Join(executableDir, "provisioning")
}

func userInventory(legacy string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	directory := filepath.Join(home, ".config", "open-aqua-photos")
	if err := os.MkdirAll(directory, 0700); err != nil {
		return "", err
	}
	target := filepath.Join(directory, "frames.json")
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		return target, err
	}
	data, err := os.ReadFile(legacy)
	if os.IsNotExist(err) {
		return target, nil
	}
	if err != nil {
		return "", err
	}
	// Link the completed copy into place so another launch cannot replace it.
	file, err := os.CreateTemp(directory, ".frames-*.json")
	if err != nil {
		return "", err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(data)
	closeErr := file.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	if err := os.Link(file.Name(), target); err != nil && !os.IsExist(err) {
		return "", err
	}
	return target, nil
}
