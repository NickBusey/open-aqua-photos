package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"syscall"
)

func frameListener(ctx context.Context, address, iface, playbackState string, device bool) (net.Listener, bool, error) {
	if device && os.Getenv("AQUA_MANAGER_LISTENER") == "3" && os.Geteuid() == 2000 {
		file := os.NewFile(3, "frame management listener")
		defer file.Close()
		listener, err := net.FileListener(file)
		return listener, false, err
	}
	if !device && iface == "" {
		return regularListener(ctx, address, iface, false)
	}
	if device && os.Geteuid() != 0 {
		return nil, false, fmt.Errorf("start the Android listener as root")
	}

	var config net.ListenConfig
	if iface != "" {
		config.Control = func(_, _ string, conn syscall.RawConn) error {
			var bindErr error
			if err := conn.Control(func(fd uintptr) {
				bindErr = syscall.SetsockoptString(int(fd), syscall.SOL_SOCKET, syscall.SO_BINDTODEVICE, iface)
			}); err != nil {
				return err
			}
			return bindErr
		}
	}
	listener, err := config.Listen(ctx, "tcp4", address)
	if err != nil || !device {
		return listener, false, err
	}
	defer listener.Close()
	file, err := listener.(*net.TCPListener).File()
	if err != nil {
		return nil, false, err
	}
	defer file.Close()
	executable, err := os.Executable()
	if err != nil {
		return nil, false, err
	}

	// The boot script installs the interface firewall before the parent binds.
	// HTTP and photo handling run with Android's shell identity and storage group.
	cmd := exec.Command(executable, os.Args[1:]...)
	cmd.Env = append(os.Environ(), "AQUA_MANAGER_LISTENER=3")
	cmd.ExtraFiles = []*os.File{file}
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Credential: &syscall.Credential{Uid: 2000, Gid: 2000, Groups: []uint32{3003, 1015}},
		Pdeathsig:  syscall.SIGTERM,
	}
	if err := cmd.Start(); err != nil {
		return nil, false, err
	}
	playbackContext, cancelPlayback := context.WithCancel(ctx)
	defer cancelPlayback()
	go publishPlayback(playbackContext, playbackState)
	file.Close()
	listener.Close()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err = <-done:
	case <-ctx.Done():
		_ = cmd.Process.Signal(syscall.SIGTERM)
		err = <-done
	}
	return nil, true, err
}
