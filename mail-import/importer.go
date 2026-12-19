package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

// maxMessageSize skips messages too large to hold in memory.
const maxMessageSize = 256 << 20

type uploadFunc func(ctx context.Context, frame Frame, name, uploader string, data []byte) error

type importer struct {
	cfg    *Config
	state  *state
	upload uploadFunc
	log    *slog.Logger
	now    func() time.Time

	mailboxesReady bool
}

// run polls until ctx ends. Connection failures back off up to 15 minutes.
func (im *importer) run(ctx context.Context) {
	interval := time.Duration(im.cfg.PollSeconds) * time.Second
	failures := 0
	for {
		wait := interval
		if err := im.poll(ctx); err != nil && ctx.Err() == nil {
			failures++
			wait = min(interval<<min(failures, 4), 15*time.Minute)
			im.log.Error("mailbox check failed", "error", err, "retryIn", wait.String())
		} else {
			failures = 0
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func (im *importer) dial() (*imapclient.Client, error) {
	settings := im.cfg.IMAP
	host, _, _ := net.SplitHostPort(settings.Address)
	tlsConfig := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	if settings.CAFile != "" {
		pem, err := os.ReadFile(settings.CAFile)
		if err != nil {
			return nil, fmt.Errorf("read imap.caFile: %w", err)
		}
		tlsConfig.RootCAs = x509.NewCertPool()
		if !tlsConfig.RootCAs.AppendCertsFromPEM(pem) {
			return nil, errors.New("imap.caFile has no PEM certificates")
		}
	}
	options := &imapclient.Options{TLSConfig: tlsConfig}
	switch settings.Security {
	case "starttls":
		return imapclient.DialStartTLS(settings.Address, options)
	case "none":
		return imapclient.DialInsecure(settings.Address, options)
	default:
		return imapclient.DialTLS(settings.Address, options)
	}
}

func (im *importer) login(ctx context.Context) (*imapclient.Client, error) {
	password, err := os.ReadFile(im.cfg.IMAP.PasswordFile)
	if err != nil {
		return nil, fmt.Errorf("read imap.passwordFile: %w", err)
	}
	client, err := im.dial()
	if err != nil {
		return nil, fmt.Errorf("connect to %s: %w", im.cfg.IMAP.Address, err)
	}
	// imapclient has no context support, so closing the connection interrupts a pending command.
	stop := context.AfterFunc(ctx, func() { client.Close() })
	go func() {
		<-client.Closed()
		stop()
	}()
	if err := client.Login(im.cfg.IMAP.Username, strings.TrimRight(string(password), "\r\n")).Wait(); err != nil {
		client.Close()
		return nil, fmt.Errorf("sign in as %s: %w", im.cfg.IMAP.Username, err)
	}
	return client, nil
}

// poll connects, handles new messages and due retries, then disconnects. Progress is saved after
// each message, so a poll cut short by its time limit resumes where it stopped.
func (im *importer) poll(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	client, err := im.login(ctx)
	if err != nil {
		return err
	}
	defer client.Close()
	if err := im.prepareMailboxes(client); err != nil {
		return err
	}
	selected, err := client.Select(im.cfg.IMAP.Mailbox, nil).Wait()
	if err != nil {
		return fmt.Errorf("open mailbox %s: %w", im.cfg.IMAP.Mailbox, err)
	}
	if err := im.syncState(client, selected); err != nil {
		return err
	}

	now := im.now()
	var due []uint32
	for uid, entry := range im.state.Retries {
		if !entry.NextAttempt.After(now) {
			due = append(due, uid)
		}
	}
	slices.Sort(due)
	for _, uid := range due {
		if err := im.handle(ctx, client, imap.UID(uid)); err != nil {
			return err
		}
	}

	found, err := client.UIDSearch(&imap.SearchCriteria{
		UID: []imap.UIDSet{{imap.UIDRange{Start: imap.UID(im.state.LastUID + 1), Stop: 0}}},
	}, nil).Wait()
	if err != nil {
		return fmt.Errorf("search %s: %w", im.cfg.IMAP.Mailbox, err)
	}
	uids := found.AllUIDs()
	slices.Sort(uids)
	for _, uid := range uids {
		// "n:*" includes the newest message even when its UID is below n.
		if uint32(uid) <= im.state.LastUID {
			continue
		}
		if err := im.handle(ctx, client, uid); err != nil {
			return err
		}
		im.state.LastUID = uint32(uid)
		if err := im.state.save(); err != nil {
			return fmt.Errorf("save state: %w", err)
		}
	}
	return client.Logout().Wait()
}

func (im *importer) prepareMailboxes(client *imapclient.Client) error {
	if im.mailboxesReady {
		return nil
	}
	for _, name := range []string{im.cfg.IMAP.ImportedMailbox, im.cfg.IMAP.RejectedMailbox} {
		if name == "" {
			continue
		}
		existing, err := client.List("", name, nil).Collect()
		if err != nil {
			return fmt.Errorf("look up mailbox %s: %w", name, err)
		}
		if len(existing) > 0 {
			continue
		}
		if err := client.Create(name, nil).Wait(); err != nil {
			return fmt.Errorf("create mailbox %s: %w", name, err)
		}
		im.log.Info("created mailbox", "mailbox", name)
	}
	im.mailboxesReady = true
	return nil
}

// syncState starts from the newest message on first use, or from the oldest with importExisting.
func (im *importer) syncState(client *imapclient.Client, selected *imap.SelectData) error {
	s := im.state
	if s.Mailbox == im.cfg.IMAP.Mailbox && s.UIDValidity == selected.UIDValidity {
		return nil
	}
	start := uint32(0)
	if !im.cfg.ImportExisting || s.Mailbox != "" {
		next := uint32(selected.UIDNext)
		if next == 0 {
			all, err := client.UIDSearch(&imap.SearchCriteria{}, nil).Wait()
			if err != nil {
				return fmt.Errorf("search %s: %w", im.cfg.IMAP.Mailbox, err)
			}
			for _, uid := range all.AllUIDs() {
				next = max(next, uint32(uid)+1)
			}
		}
		start = max(next, 1) - 1
	}
	if s.Mailbox != "" {
		im.log.Warn("the mailbox was replaced or renumbered; importing only messages that arrive from now on",
			"mailbox", im.cfg.IMAP.Mailbox, "pendingRetriesDropped", len(s.Retries))
	} else if start == 0 {
		im.log.Info("importing existing messages", "mailbox", im.cfg.IMAP.Mailbox, "messages", selected.NumMessages)
	} else {
		im.log.Info("watching for new messages", "mailbox", im.cfg.IMAP.Mailbox)
	}
	s.Mailbox, s.UIDValidity, s.LastUID, s.Retries = im.cfg.IMAP.Mailbox, selected.UIDValidity, start, nil
	return s.save()
}

// handle imports one message. It returns an error only when the connection or the state file
// fails; problems with the message itself are logged.
func (im *importer) handle(ctx context.Context, client *imapclient.Client, uid imap.UID) error {
	log := im.log.With("uid", uint32(uid))
	retry := im.state.Retries[uint32(uid)]
	set := imap.UIDSetNum(uid)
	sizes, err := client.Fetch(set, &imap.FetchOptions{UID: true, RFC822Size: true, InternalDate: true}).Collect()
	if err != nil {
		return fmt.Errorf("read message %d: %w", uid, err)
	}
	if len(sizes) == 0 {
		if retry != nil {
			log.Warn("message left the mailbox before every frame received its photos", "frames", retry.Frames)
			return im.clearRetry(uid)
		}
		return nil
	}
	if sizes[0].RFC822Size > maxMessageSize {
		log.Warn("skipped message larger than 256 MiB", "bytes", sizes[0].RFC822Size)
		return im.finish(client, uid, im.cfg.IMAP.RejectedMailbox)
	}
	section := &imap.FetchItemBodySection{Peek: true}
	bodies, err := client.Fetch(set, &imap.FetchOptions{UID: true, BodySection: []*imap.FetchItemBodySection{section}}).Collect()
	if err != nil {
		return fmt.Errorf("read message %d: %w", uid, err)
	}
	if len(bodies) == 0 {
		return nil
	}
	parsed, err := parseMessage(bodies[0].FindBodySection(section), sizes[0].InternalDate, im.cfg.AlbumFolder, *im.cfg.MinimumEdgePixels)
	if err != nil {
		log.Warn("skipped unreadable message", "error", err)
		return im.finish(client, uid, im.cfg.IMAP.RejectedMailbox)
	}
	log = log.With("from", parsed.from)
	if parsed.messageID != "" {
		log = log.With("messageId", parsed.messageID)
	}

	destination, known := im.cfg.routeFor(parsed.from, parsed.fromName)
	if !known {
		log.Info("ignored message from a sender with no frames")
		return im.finish(client, uid, im.cfg.IMAP.RejectedMailbox)
	}
	if !im.cfg.AllowUnauthenticatedSenders {
		if ok, reason := verifySender(parsed.authHeaders, im.cfg.TrustedAuthServIDs, parsed.from); !ok {
			log.Warn("rejected message whose sender could not be verified", "reason", reason)
			return im.finish(client, uid, im.cfg.IMAP.RejectedMailbox)
		}
	}
	for _, skipped := range parsed.skipped {
		log.Info("skipped attachment", "detail", skipped)
	}
	if len(parsed.photos) == 0 {
		log.Info("message had no photos to import")
		return im.finish(client, uid, im.cfg.IMAP.ImportedMailbox)
	}

	frames := destination.frames
	if retry != nil {
		frames = slices.DeleteFunc(slices.Clone(frames), func(frame Frame) bool {
			return !slices.Contains(retry.Frames, frame.Host)
		})
	}
	var pending []string
	for _, frame := range frames {
		sent := 0
		var failure error
		for _, p := range parsed.photos {
			err := im.upload(ctx, frame, p.name, destination.uploader, p.data)
			if err == nil {
				sent++
				continue
			}
			var refused permanentError
			if errors.As(err, &refused) {
				log.Warn("frame refused a photo", "frame", frame.Host, "photo", p.name, "error", err)
				continue
			}
			failure = err
			break
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if failure != nil {
			pending = append(pending, frame.Host)
			log.Warn("could not reach frame; will retry", "frame", frame.Host, "error", failure)
			continue
		}
		log.Info("sent photos", "frame", frame.Host, "photos", sent, "uploader", destination.uploader)
	}

	if len(pending) == 0 {
		if err := im.finish(client, uid, im.cfg.IMAP.ImportedMailbox); err != nil {
			return err
		}
		return im.clearRetry(uid)
	}
	now := im.now()
	if retry == nil {
		retry = &retryEntry{FirstTried: now}
	}
	retry.Frames = pending
	retry.Attempts++
	retry.NextAttempt = now.Add(retryDelay(retry.Attempts - 1))
	if now.Sub(retry.FirstTried) > time.Duration(im.cfg.RetryHours)*time.Hour {
		log.Error("gave up sending photos; the message stays in the mailbox", "frames", pending,
			"since", retry.FirstTried.Format(time.RFC3339))
		return im.clearRetry(uid)
	}
	if im.state.Retries == nil {
		im.state.Retries = make(map[uint32]*retryEntry)
	}
	im.state.Retries[uint32(uid)] = retry
	return im.state.save()
}

func (im *importer) clearRetry(uid imap.UID) error {
	if _, ok := im.state.Retries[uint32(uid)]; !ok {
		return nil
	}
	delete(im.state.Retries, uint32(uid))
	return im.state.save()
}

// finish marks a handled message as read and files it, if a mailbox is configured.
func (im *importer) finish(client *imapclient.Client, uid imap.UID, mailbox string) error {
	set := imap.UIDSetNum(uid)
	if *im.cfg.IMAP.MarkSeen {
		if err := client.Store(set, &imap.StoreFlags{Op: imap.StoreFlagsAdd, Silent: true, Flags: []imap.Flag{imap.FlagSeen}}, nil).Close(); err != nil {
			return fmt.Errorf("mark message %d as read: %w", uid, err)
		}
	}
	if mailbox != "" {
		if _, err := client.Move(set, mailbox).Wait(); err != nil {
			return fmt.Errorf("move message %d to %s: %w", uid, mailbox, err)
		}
	}
	return nil
}
