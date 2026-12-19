package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
)

type mailFixture struct {
	user    *imapmemserver.User
	address string
}

func startMailServer(t *testing.T) *mailFixture {
	t.Helper()
	memory := imapmemserver.New()
	user := imapmemserver.NewUser("frames", "secret")
	if err := user.Create("INBOX", nil); err != nil {
		t.Fatal(err)
	}
	memory.AddUser(user)
	server := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return memory.NewSession(), nil, nil
		},
		Caps:         imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapIMAP4rev2: {}},
		InsecureAuth: true,
		Logger:       slog.NewLogLogger(slog.DiscardHandler, slog.LevelError),
	})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go server.Serve(listener)
	t.Cleanup(func() { server.Close() })
	return &mailFixture{user: user, address: listener.Addr().String()}
}

func (f *mailFixture) deliver(t *testing.T, raw []byte) {
	t.Helper()
	if _, err := f.user.Append("INBOX", bytes.NewReader(raw), &imap.AppendOptions{}); err != nil {
		t.Fatal(err)
	}
}

// mailbox lists each message's From header and flags in a mailbox.
func (f *mailFixture) mailbox(t *testing.T, name string) (count int, seen int) {
	t.Helper()
	client, err := imapclient.DialInsecure(f.address, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if err := client.Login("frames", "secret").Wait(); err != nil {
		t.Fatal(err)
	}
	selected, err := client.Select(name, nil).Wait()
	if err != nil {
		t.Fatal(err)
	}
	if selected.NumMessages == 0 {
		return 0, 0
	}
	messages, err := client.Fetch(imap.SeqSetNum(1, selected.NumMessages), &imap.FetchOptions{Flags: true}).Collect()
	if err != nil {
		t.Fatal(err)
	}
	for _, message := range messages {
		if slices.Contains(message.Flags, imap.FlagSeen) {
			seen++
		}
	}
	return len(messages), seen
}

type fakeFrames struct {
	mu       sync.Mutex
	offline  map[string]bool
	received map[string][]string
	uploader map[string]string
}

func (f *fakeFrames) upload(_ context.Context, frame Frame, name, uploader string, _ []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.offline[frame.Host] {
		return errors.New("connection refused")
	}
	if slices.Contains(f.received[frame.Host], name) {
		return nil // the frame answers 409, which counts as sent
	}
	f.received[frame.Host] = append(f.received[frame.Host], name)
	f.uploader[name] = uploader
	return nil
}

func TestImporter(t *testing.T) {
	mail := startMailServer(t)
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "imap-password"), "secret\n")
	path := writeFile(t, filepath.Join(dir, "config.json"), `{
		"imap": {"address": "`+mail.address+`", "security": "none", "username": "frames", "passwordFile": "imap-password",
			"importedMailbox": "Aqua/Imported", "rejectedMailbox": "Aqua/Rejected"},
		"trustedAuthServIds": ["mx.example.net"],
		"importExisting": true,
		"stateFile": "state.json",
		"frames": [
			{"host": "kitchen", "apiUrl": "https://kitchen.example:8787", "apiTokenFile": "token"},
			{"host": "den", "apiUrl": "https://den.example:8787", "apiTokenFile": "token"}
		],
		"senders": [{"address": "gran@family.example", "name": "Grandma", "frames": ["kitchen", "den"]}]
	}`)
	cfg, err := loadConfig(path)
	if err != nil {
		t.Fatal(err)
	}

	photoData := encodedImage(t, 1600, 1200, "jpeg")
	verified := []string{"mx.example.net; dkim=pass header.d=family.example; dmarc=pass header.from=family.example"}
	mail.deliver(t, buildMessage("Gran <gran@family.example>", verified,
		attachment{"image/jpeg", "attachment", "beach.jpg", photoData}))
	mail.deliver(t, buildMessage("Gran <gran@family.example>", []string{"mx.example.net; dmarc=fail header.from=family.example"},
		attachment{"image/jpeg", "attachment", "spoofed.jpg", photoData}))
	mail.deliver(t, buildMessage("stranger@elsewhere.example", nil,
		attachment{"image/jpeg", "attachment", "spam.jpg", photoData}))

	frames := &fakeFrames{offline: map[string]bool{"den": true}, received: map[string][]string{}, uploader: map[string]string{}}
	clock := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	saved, _ := loadState(cfg.StateFile)
	im := &importer{cfg: cfg, state: saved, upload: frames.upload, now: func() time.Time { return clock },
		log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	ctx := context.Background()

	if err := im.poll(ctx); err != nil {
		t.Fatal(err)
	}
	if len(frames.received["kitchen"]) != 1 || len(frames.received["den"]) != 0 {
		t.Fatalf("received = %v", frames.received)
	}
	if got := frames.uploader[frames.received["kitchen"][0]]; got != "Grandma" {
		t.Errorf("uploader = %q", got)
	}
	if n, _ := mail.mailbox(t, "Aqua/Rejected"); n != 2 {
		t.Errorf("rejected mailbox has %d messages, want the spoofed and unknown senders", n)
	}
	if n, seen := mail.mailbox(t, "INBOX"); n != 1 || seen != 0 {
		t.Errorf("INBOX has %d messages (%d read); the photo waiting for den should stay unread", n, seen)
	}
	if len(im.state.Retries) != 1 {
		t.Fatalf("retries = %+v", im.state.Retries)
	}

	// The den frame comes back. A restart reads the state file again.
	frames.offline["den"] = false
	clock = clock.Add(2 * time.Minute)
	restored, err := loadState(cfg.StateFile)
	if err != nil {
		t.Fatal(err)
	}
	im.state = restored
	if err := im.poll(ctx); err != nil {
		t.Fatal(err)
	}
	if len(frames.received["den"]) != 1 || len(frames.received["kitchen"]) != 1 {
		t.Errorf("after retry, received = %v; kitchen must not get a duplicate", frames.received)
	}
	if n, seen := mail.mailbox(t, "Aqua/Imported"); n != 1 || seen != 1 {
		t.Errorf("imported mailbox has %d messages (%d read)", n, seen)
	}
	if n, _ := mail.mailbox(t, "INBOX"); n != 0 {
		t.Errorf("INBOX still has %d messages", n)
	}
	if len(im.state.Retries) != 0 {
		t.Errorf("retries = %+v", im.state.Retries)
	}

	// A later message is picked up and nothing old is repeated.
	mail.deliver(t, buildMessage("gran@family.example", verified,
		attachment{"image/png", "attachment", "garden.png", encodedImage(t, 800, 800, "png")}))
	if err := im.poll(ctx); err != nil {
		t.Fatal(err)
	}
	if len(frames.received["den"]) != 2 || len(frames.received["kitchen"]) != 2 {
		t.Errorf("received = %v", frames.received)
	}
}

func TestImporterStartsWithNewMessagesOnly(t *testing.T) {
	mail := startMailServer(t)
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "imap-password"), "secret")
	path := writeFile(t, filepath.Join(dir, "config.json"), `{
		"imap": {"address": "`+mail.address+`", "security": "none", "username": "frames", "passwordFile": "imap-password"},
		"allowUnauthenticatedSenders": true,
		"stateFile": "state.json",
		"frames": [{"host": "kitchen", "apiUrl": "https://kitchen.example:8787", "apiTokenFile": "token"}],
		"senders": [{"address": "@family.example", "frames": ["kitchen"]}]
	}`)
	cfg, err := loadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	photoData := encodedImage(t, 1600, 1200, "jpeg")
	mail.deliver(t, buildMessage("gran@family.example", nil, attachment{"image/jpeg", "attachment", "old.jpg", photoData}))

	frames := &fakeFrames{received: map[string][]string{}, uploader: map[string]string{}}
	saved, _ := loadState(cfg.StateFile)
	im := &importer{cfg: cfg, state: saved, upload: frames.upload, now: time.Now, log: slog.New(slog.DiscardHandler)}
	if err := im.poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(frames.received["kitchen"]) != 0 {
		t.Fatalf("existing mail was imported: %v", frames.received)
	}
	mail.deliver(t, buildMessage("Cousin Sam <sam@family.example>", nil, attachment{"image/jpeg", "attachment", "new.jpg", encodedImage(t, 900, 1600, "jpeg")}))
	if err := im.poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(frames.received["kitchen"]) != 1 || frames.uploader[frames.received["kitchen"][0]] != "Cousin Sam" {
		t.Errorf("received = %v, uploaders = %v", frames.received, frames.uploader)
	}
	if n, seen := mail.mailbox(t, "INBOX"); n != 2 || seen != 1 {
		t.Errorf("INBOX has %d messages (%d read), want the new one marked read in place", n, seen)
	}
}
