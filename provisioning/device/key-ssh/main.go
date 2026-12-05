package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/creack/pty"
	"golang.org/x/crypto/ssh"
)

func main() {
	address := flag.String("listen", "", "IPv4 address and port")
	device := flag.String("interface", "", "network interface for incoming connections")
	authorizedFile := flag.String("authorized-key", "authorized-key", "client public key")
	hostFile := flag.String("host-key", "host-key", "server private key")
	printHostKey := flag.Bool("print-host-key", false, "initialize the host key if needed and print its public key")
	flag.Parse()

	hostKey, err := loadHostKey(*hostFile, *printHostKey)
	if err != nil {
		log.Fatal(err)
	}
	if *printHostKey {
		fmt.Print(string(ssh.MarshalAuthorizedKey(hostKey.PublicKey())))
		return
	}
	if *address == "" || *device == "" {
		log.Fatal("a listen address and a network interface are required")
	}
	data, err := os.ReadFile(*authorizedFile)
	if err != nil {
		log.Fatal(err)
	}
	authorized, _, options, remaining, err := ssh.ParseAuthorizedKey(data)
	if err != nil || len(options) != 0 || len(bytes.TrimSpace(remaining)) != 0 {
		log.Fatal("expected a single public key with no options")
	}
	config := &ssh.ServerConfig{
		PublicKeyCallback: func(conn ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if conn.User() == "shell" && bytes.Equal(authorized.Marshal(), key.Marshal()) {
				return nil, nil
			}
			return nil, errors.New("unknown account or key")
		},
	}
	config.AddHostKey(hostKey)

	listenConfig := net.ListenConfig{Control: func(_, _ string, conn syscall.RawConn) error {
		var bindErr error
		if err := conn.Control(func(fd uintptr) {
			bindErr = syscall.SetsockoptString(int(fd), syscall.SOL_SOCKET, syscall.SO_BINDTODEVICE, *device)
		}); err != nil {
			return err
		}
		return bindErr
	}}
	listener, err := listenConfig.Listen(context.Background(), "tcp4", *address)
	if err != nil {
		log.Fatal(err)
	}
	defer listener.Close()
	for {
		conn, err := listener.Accept()
		if err != nil {
			log.Fatal(err)
		}
		go serve(conn, config)
	}
}

func loadHostKey(path string, create bool) (ssh.Signer, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) && create {
		_, key, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return nil, err
		}
		der, err := x509.MarshalPKCS8PrivateKey(key)
		if err != nil {
			return nil, err
		}
		tmp, err := os.CreateTemp(filepath.Dir(path), ".host-key-*")
		if err != nil {
			return nil, err
		}
		defer os.Remove(tmp.Name())
		writeErr := pem.Encode(tmp, &pem.Block{Type: "PRIVATE KEY", Bytes: der})
		closeErr := tmp.Close()
		if err := errors.Join(writeErr, closeErr); err != nil {
			return nil, err
		}
		if err := os.Link(tmp.Name(), path); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		return ssh.ParsePrivateKey(data)
	}
	if err != nil {
		return nil, err
	}
	return ssh.ParsePrivateKey(data)
}

func serve(conn net.Conn, config *ssh.ServerConfig) {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	client, channels, requests, err := ssh.NewServerConn(conn, config)
	if err != nil {
		return
	}
	conn.SetDeadline(time.Time{})
	defer client.Close()
	go ssh.DiscardRequests(requests)
	for next := range channels {
		if next.ChannelType() != "session" {
			next.Reject(ssh.UnknownChannelType, "only command sessions are supported")
			continue
		}
		channel, requests, err := next.Accept()
		if err == nil {
			go serveSession(channel, requests)
		}
	}
}

type terminalRequest struct {
	Term                    string
	Columns, Rows           uint32
	PixelWidth, PixelHeight uint32
	Modes                   string
}

type windowSize struct {
	Columns, Rows           uint32
	PixelWidth, PixelHeight uint32
}

func (s windowSize) size() *pty.Winsize {
	return &pty.Winsize{Cols: uint16(s.Columns), Rows: uint16(s.Rows)}
}

func serveSession(channel ssh.Channel, requests <-chan *ssh.Request) {
	defer channel.Close()
	var terminal *terminalRequest
	for request := range requests {
		switch request.Type {
		case "pty-req":
			var setup terminalRequest
			ok := terminal == nil && ssh.Unmarshal(request.Payload, &setup) == nil
			if ok {
				terminal = &setup
			}
			request.Reply(ok, nil)
		case "exec", "shell":
			var command struct{ Command string }
			ok := (request.Type == "shell" && len(request.Payload) == 0) ||
				(request.Type == "exec" && ssh.Unmarshal(request.Payload, &command) == nil)
			if !ok {
				request.Reply(false, nil)
				continue
			}
			runSession(channel, requests, request, command.Command, terminal)
			return
		default:
			request.Reply(false, nil)
		}
	}
}

func runSession(channel ssh.Channel, requests <-chan *ssh.Request, request *ssh.Request, command string, terminal *terminalRequest) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	args := []string{"2000", "/system/bin/sh"}
	if request.Type == "exec" {
		args = append(args, "-c", command)
	} else if terminal != nil {
		args = append(args, "-i")
	}
	cmd := exec.CommandContext(ctx, "/system/xbin/su", args...)
	cmd.Dir = "/data/local/tmp"
	cmd.Env = []string{"PATH=/system/bin:/system/xbin", "HOME=/data/local/tmp", "USER=shell"}

	var console *os.File
	var input io.WriteCloser
	var err error
	if terminal != nil {
		cmd.Env = append(cmd.Env, "TERM="+terminal.Term)
		size := windowSize{terminal.Columns, terminal.Rows, terminal.PixelWidth, terminal.PixelHeight}
		console, err = pty.StartWithSize(cmd, size.size())
		input = console
	} else {
		cmd.Stdout, cmd.Stderr = channel, channel.Stderr()
		input, err = cmd.StdinPipe()
		if err == nil {
			err = cmd.Start()
		}
	}
	if err != nil {
		if input != nil && console == nil && terminal == nil {
			input.Close()
		}
		request.Reply(false, nil)
		return
	}
	request.Reply(true, nil)
	go func() {
		io.Copy(input, channel)
		if console == nil {
			input.Close()
		}
	}()
	go func() {
		for req := range requests {
			var size windowSize
			ok := console != nil && req.Type == "window-change" && ssh.Unmarshal(req.Payload, &size) == nil
			if ok {
				ok = pty.Setsize(console, size.size()) == nil
			}
			req.Reply(ok, nil)
		}
		cancel()
	}()

	if console != nil {
		defer console.Close()
		io.Copy(channel, console)
	}
	status := uint32(0)
	if err := cmd.Wait(); err != nil {
		status = 1
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() >= 0 {
			status = uint32(exit.ExitCode())
		}
	}
	channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{status}))
}
