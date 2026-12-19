package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

const (
	defaultPollSeconds       = 60
	defaultMinimumEdgePixels = 600
	defaultRetryHours        = 7 * 24
)

// Config describes one watched mailbox and where each sender's photos go.
type Config struct {
	IMAP                        IMAPConfig `json:"imap"`
	PollSeconds                 int        `json:"pollSeconds"`
	StateFile                   string     `json:"stateFile"`
	ImportExisting              bool       `json:"importExisting"`
	TrustedAuthServIDs          []string   `json:"trustedAuthServIds"`
	AllowUnauthenticatedSenders bool       `json:"allowUnauthenticatedSenders"`
	AlbumFolder                 string     `json:"albumFolder"`
	MinimumEdgePixels           *int       `json:"minimumEdgePixels"`
	RetryHours                  int        `json:"retryHours"`
	FramesFile                  string     `json:"framesFile"`
	Frames                      []Frame    `json:"frames"`
	Senders                     []Sender   `json:"senders"`

	frames map[string]Frame
}

type IMAPConfig struct {
	Address         string `json:"address"`
	Security        string `json:"security"`
	CAFile          string `json:"caFile"`
	Username        string `json:"username"`
	PasswordFile    string `json:"passwordFile"`
	Mailbox         string `json:"mailbox"`
	MarkSeen        *bool  `json:"markSeen"`
	ImportedMailbox string `json:"importedMailbox"`
	RejectedMailbox string `json:"rejectedMailbox"`
}

// Frame uses the same fields as the desktop dashboard's frames.json, so that inventory can be reused.
type Frame struct {
	Name           string `json:"name"`
	Host           string `json:"host"`
	SSHConfig      string `json:"sshConfig,omitempty"`
	APIURL         string `json:"apiUrl"`
	APIFallbackURL string `json:"apiFallbackUrl"`
	APITokenFile   string `json:"apiTokenFile"`
	APICAFile      string `json:"apiCaFile"`
}

// Sender routes one address, or every address at a domain when written as "@example.com".
type Sender struct {
	Address string   `json:"address"`
	Name    string   `json:"name"`
	Frames  []string `json:"frames"`
}

func defaultConfigPath() string {
	if dir := os.Getenv("CONFIGURATION_DIRECTORY"); dir != "" {
		return filepath.Join(firstPath(dir), "config.json")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "open-aqua-photos", "mail-import.json")
}

func defaultStatePath() string {
	if dir := os.Getenv("STATE_DIRECTORY"); dir != "" {
		return filepath.Join(firstPath(dir), "state.json")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "open-aqua-photos", "mail-import.json")
}

// firstPath picks the first entry of a systemd directory list such as "/var/lib/a:/var/lib/b".
func firstPath(list string) string {
	first, _, _ := strings.Cut(list, ":")
	return first
}

func decodeStrict(data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	return decoder.Decode(target)
}

func loadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cfg Config
	if err := decodeStrict(data, &cfg); err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	base := filepath.Dir(path)
	resolve := func(name string) string {
		if name == "" {
			return ""
		}
		if name == "~" || strings.HasPrefix(name, "~/") {
			home, _ := os.UserHomeDir()
			return filepath.Join(home, strings.TrimPrefix(name[1:], "/"))
		}
		if !filepath.IsAbs(name) {
			return filepath.Join(base, name)
		}
		return name
	}
	cfg.IMAP.CAFile = resolve(cfg.IMAP.CAFile)
	cfg.IMAP.PasswordFile = resolve(cfg.IMAP.PasswordFile)
	cfg.StateFile = resolve(cfg.StateFile)
	if cfg.FramesFile != "" {
		cfg.FramesFile = resolve(cfg.FramesFile)
		inventory, err := os.ReadFile(cfg.FramesFile)
		if err != nil {
			return nil, fmt.Errorf("read frames file: %w", err)
		}
		var frames []Frame
		if err := decodeStrict(inventory, &frames); err != nil {
			return nil, fmt.Errorf("read %s: %w", cfg.FramesFile, err)
		}
		// The inventory's own relative paths are relative to the inventory.
		inventoryBase := filepath.Dir(cfg.FramesFile)
		for i := range frames {
			for _, field := range []*string{&frames[i].APITokenFile, &frames[i].APICAFile} {
				if *field != "" && !filepath.IsAbs(*field) && !strings.HasPrefix(*field, "~") {
					*field = filepath.Join(inventoryBase, *field)
				}
			}
		}
		cfg.Frames = append(frames, cfg.Frames...)
	}
	for i := range cfg.Frames {
		cfg.Frames[i].APITokenFile = resolve(cfg.Frames[i].APITokenFile)
		cfg.Frames[i].APICAFile = resolve(cfg.Frames[i].APICAFile)
	}
	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &cfg, nil
}

func (cfg *Config) validate() error {
	imapCfg := &cfg.IMAP
	host, port, err := net.SplitHostPort(imapCfg.Address)
	if err != nil || host == "" || port == "" {
		return errors.New(`imap.address must be "host:port", for example "imap.example.com:993"`)
	}
	switch imapCfg.Security {
	case "":
		imapCfg.Security = "tls"
	case "tls", "starttls":
	case "none":
		if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
			return errors.New(`imap.security "none" is only allowed for a mail server on this computer`)
		}
	default:
		return errors.New(`imap.security must be "tls", "starttls", or "none"`)
	}
	if imapCfg.Username == "" || imapCfg.PasswordFile == "" {
		return errors.New("imap.username and imap.passwordFile are required")
	}
	if imapCfg.Mailbox == "" {
		imapCfg.Mailbox = "INBOX"
	}
	if imapCfg.MarkSeen == nil {
		markSeen := true
		imapCfg.MarkSeen = &markSeen
	}
	for _, other := range []string{imapCfg.ImportedMailbox, imapCfg.RejectedMailbox} {
		if other != "" && strings.EqualFold(other, imapCfg.Mailbox) {
			return errors.New("imap.importedMailbox and imap.rejectedMailbox must differ from imap.mailbox")
		}
	}

	if cfg.PollSeconds == 0 {
		cfg.PollSeconds = defaultPollSeconds
	}
	if cfg.PollSeconds < 15 {
		return errors.New("pollSeconds must be at least 15")
	}
	if cfg.StateFile == "" {
		cfg.StateFile = defaultStatePath()
	}
	if cfg.RetryHours == 0 {
		cfg.RetryHours = defaultRetryHours
	}
	if cfg.RetryHours < 1 {
		return errors.New("retryHours must be at least 1")
	}
	if cfg.MinimumEdgePixels == nil {
		edge := defaultMinimumEdgePixels
		cfg.MinimumEdgePixels = &edge
	}
	if *cfg.MinimumEdgePixels < 0 {
		return errors.New("minimumEdgePixels cannot be negative")
	}
	for i, id := range cfg.TrustedAuthServIDs {
		id = strings.ToLower(strings.TrimSpace(id))
		if id == "" || strings.ContainsAny(id, " ;") || (strings.Contains(id, "*") && (!strings.HasPrefix(id, "*.") || strings.Count(id, "*") > 1)) {
			return fmt.Errorf("trustedAuthServIds entry %q must be a host name or a pattern such as *.example.com", id)
		}
		cfg.TrustedAuthServIDs[i] = id
	}
	if len(cfg.TrustedAuthServIDs) == 0 && !cfg.AllowUnauthenticatedSenders {
		return errors.New("set trustedAuthServIds to the authserv-id your mail provider writes in Authentication-Results headers, " +
			"or set allowUnauthenticatedSenders to true to trust unverified From addresses")
	}
	cfg.AlbumFolder = strings.Trim(cfg.AlbumFolder, "/")
	if cfg.AlbumFolder != "" && !validAlbumPath(cfg.AlbumFolder) {
		return errors.New("albumFolder must be a relative folder whose names do not start with a dot")
	}

	cfg.frames = make(map[string]Frame, len(cfg.Frames))
	for _, frame := range cfg.Frames {
		if frame.Host == "" {
			return fmt.Errorf("frame %q needs a host", frame.Name)
		}
		if _, dup := cfg.frames[frame.Host]; dup {
			return fmt.Errorf("frame host %q is listed twice", frame.Host)
		}
		cfg.frames[frame.Host] = frame
	}
	if len(cfg.Senders) == 0 {
		return errors.New("add at least one entry to senders")
	}
	seen := make(map[string]bool, len(cfg.Senders))
	for i := range cfg.Senders {
		sender := &cfg.Senders[i]
		sender.Address = strings.ToLower(strings.TrimSpace(sender.Address))
		sender.Name = strings.TrimSpace(sender.Name)
		if !validSenderPattern(sender.Address) {
			return fmt.Errorf("sender %q must be an email address or a domain written as @example.com", sender.Address)
		}
		if seen[sender.Address] {
			return fmt.Errorf("sender %q is listed twice", sender.Address)
		}
		seen[sender.Address] = true
		if !validUploader(sender.Name) {
			return fmt.Errorf("sender %q has a name longer than 80 characters or with control characters", sender.Address)
		}
		if len(sender.Frames) == 0 {
			return fmt.Errorf("sender %q needs at least one frame", sender.Address)
		}
		for _, host := range sender.Frames {
			frame, ok := cfg.frames[host]
			if !ok {
				return fmt.Errorf("sender %q uses unknown frame %q", sender.Address, host)
			}
			if err := validFrameAPI(frame); err != nil {
				return fmt.Errorf("frame %q: %w", host, err)
			}
		}
	}
	return nil
}

func validSenderPattern(pattern string) bool {
	if domain, ok := strings.CutPrefix(pattern, "@"); ok {
		return domain != "" && !strings.ContainsAny(domain, "@ ")
	}
	address, err := mail.ParseAddress(pattern)
	return err == nil && strings.EqualFold(address.Address, pattern)
}

func validFrameAPI(frame Frame) error {
	if frame.APIURL == "" || frame.APITokenFile == "" {
		return errors.New("photo import needs apiUrl and apiTokenFile")
	}
	for _, raw := range []string{frame.APIURL, frame.APIFallbackURL} {
		if raw == "" {
			continue
		}
		base, err := url.Parse(raw)
		if err != nil || base.Host == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" {
			return fmt.Errorf("invalid manager URL %q", raw)
		}
		ip := net.ParseIP(base.Hostname())
		if base.Scheme != "https" && !(base.Scheme == "http" && ip != nil && ip.IsLoopback()) {
			return fmt.Errorf("manager URL %q must use HTTPS", raw)
		}
	}
	return nil
}

// validAlbumPath matches the frame manager's rules for album paths.
func validAlbumPath(name string) bool {
	if len(name) > 2048 {
		return false
	}
	for _, component := range strings.Split(name, "/") {
		if component == "" || strings.HasPrefix(component, ".") ||
			strings.Contains(component, "\\") || strings.ContainsFunc(component, unicode.IsControl) {
			return false
		}
	}
	return true
}

func validUploader(name string) bool {
	return len([]rune(name)) <= 80 && !strings.ContainsFunc(name, unicode.IsControl)
}

// route is where one message's photos go and how they are credited.
type route struct {
	frames   []Frame
	uploader string
}

// routeFor matches an exact address before a domain entry.
func (cfg *Config) routeFor(address, displayName string) (route, bool) {
	address = strings.ToLower(address)
	_, domain, ok := strings.Cut(address, "@")
	if !ok {
		return route{}, false
	}
	var match *Sender
	for i := range cfg.Senders {
		if cfg.Senders[i].Address == address {
			match = &cfg.Senders[i]
			break
		}
		if match == nil && cfg.Senders[i].Address == "@"+domain {
			match = &cfg.Senders[i]
		}
	}
	if match == nil {
		return route{}, false
	}
	uploader := match.Name
	if uploader == "" {
		uploader = strings.TrimSpace(displayName)
	}
	if uploader == "" {
		uploader, _, _ = strings.Cut(address, "@")
	}
	uploader = truncateRunes(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, uploader), 80)
	r := route{uploader: uploader}
	for _, host := range match.Frames {
		r.frames = append(r.frames, cfg.frames[host])
	}
	return r, true
}

func truncateRunes(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return strings.TrimSpace(string(runes[:limit]))
}
