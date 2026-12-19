// Command aqua-mail-import watches an IMAP mailbox and sends emailed photos to Aqua frames,
// choosing the frames from the sender's address.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	configPath := flag.String("config", defaultConfigPath(), "configuration file")
	once := flag.Bool("once", false, "check the mailbox once and exit")
	check := flag.Bool("check", false, "validate the configuration, sign in to the mailbox, reach each frame, and exit")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if os.Getenv("JOURNAL_STREAM") != "" {
		// journald adds its own timestamps.
		logger = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
			ReplaceAttr: func(groups []string, attr slog.Attr) slog.Attr {
				if len(groups) == 0 && attr.Key == slog.TimeKey {
					return slog.Attr{}
				}
				return attr
			},
		}))
	}

	cfg, err := loadConfig(*configPath)
	if err != nil {
		logger.Error("invalid configuration", "error", err)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	frames := &frameClient{}
	if *check {
		os.Exit(runCheck(ctx, cfg, frames))
	}
	saved, err := loadState(cfg.StateFile)
	if err != nil {
		logger.Error("could not read the state file", "path", cfg.StateFile, "error", err)
		os.Exit(1)
	}
	im := &importer{cfg: cfg, state: saved, upload: frames.upload, log: logger, now: time.Now}
	if *once {
		if err := im.poll(ctx); err != nil {
			logger.Error("mailbox check failed", "error", err)
			os.Exit(1)
		}
		return
	}
	logger.Info("starting", "mailbox", cfg.IMAP.Mailbox, "server", cfg.IMAP.Address, "senders", len(cfg.Senders),
		"pollSeconds", cfg.PollSeconds)
	im.run(ctx)
}

func runCheck(ctx context.Context, cfg *Config, frames *frameClient) int {
	failed := false
	report := func(label string, err error) {
		if err != nil {
			failed = true
			fmt.Printf("✗ %s: %v\n", label, err)
		} else {
			fmt.Printf("✓ %s\n", label)
		}
	}
	report("configuration", nil)
	im := &importer{cfg: cfg, log: slog.New(slog.DiscardHandler), now: time.Now}
	client, err := im.login(ctx)
	if err == nil {
		_, err = client.Select(cfg.IMAP.Mailbox, nil).Wait()
		client.Close()
	}
	report(fmt.Sprintf("mailbox %s on %s", cfg.IMAP.Mailbox, cfg.IMAP.Address), err)

	checked := map[string]bool{}
	for _, sender := range cfg.Senders {
		for _, host := range sender.Frames {
			if checked[host] {
				continue
			}
			checked[host] = true
			check, cancel := context.WithTimeout(ctx, 40*time.Second)
			report("frame "+host, frames.status(check, cfg.frames[host]))
			cancel()
		}
	}
	if failed {
		return 1
	}
	return 0
}
