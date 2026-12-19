package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, name, content string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return name
}

func TestLoadConfig(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "inventory", "frames.json"), `[
		{"name": "Kitchen", "host": "kitchen", "apiUrl": "https://kitchen.example:8787", "apiTokenFile": "kitchen/manager-token"},
		{"name": "SSH only", "host": "garage", "sshConfig": "~/.ssh/garage.conf"}
	]`)
	path := writeFile(t, filepath.Join(dir, "config.json"), `{
		"imap": {"address": "imap.example.net:993", "username": "frames@example.net", "passwordFile": "imap-password"},
		"trustedAuthServIds": ["mx.example.net"],
		"framesFile": "inventory/frames.json",
		"frames": [{"name": "Den", "host": "den", "apiUrl": "https://den.example:8787", "apiTokenFile": "/etc/den-token"}],
		"senders": [
			{"address": "Gran@Family.Example", "name": "Grandma", "frames": ["kitchen", "den"]},
			{"address": "@family.example", "frames": ["den"]}
		]
	}`)
	cfg, err := loadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.IMAP.Mailbox != "INBOX" || cfg.IMAP.Security != "tls" || !*cfg.IMAP.MarkSeen || cfg.PollSeconds != 60 {
		t.Errorf("defaults not applied: %+v", cfg.IMAP)
	}
	if cfg.IMAP.PasswordFile != filepath.Join(dir, "imap-password") {
		t.Errorf("password file = %q", cfg.IMAP.PasswordFile)
	}
	if got := cfg.frames["kitchen"].APITokenFile; got != filepath.Join(dir, "inventory", "kitchen", "manager-token") {
		t.Errorf("inventory token path = %q", got)
	}

	exact, ok := cfg.routeFor("gran@family.example", "Jo")
	if !ok || exact.uploader != "Grandma" || len(exact.frames) != 2 {
		t.Errorf("exact route = %+v", exact)
	}
	domain, ok := cfg.routeFor("Cousin@family.example", "Cousin Sam")
	if !ok || domain.uploader != "Cousin Sam" || len(domain.frames) != 1 || domain.frames[0].Host != "den" {
		t.Errorf("domain route = %+v", domain)
	}
	if _, ok := cfg.routeFor("stranger@elsewhere.example", ""); ok {
		t.Error("unknown senders must not be routed")
	}
}

func TestConfigValidation(t *testing.T) {
	base := `"imap": {"address": "imap.example.net:993", "username": "u", "passwordFile": "/p"},
		"frames": [
			{"host": "den", "apiUrl": "https://den.example:8787", "apiTokenFile": "/t"},
			{"host": "garage"}
		]`
	tests := map[string]string{
		"authentication":  `{` + base + `, "senders": [{"address": "a@b.example", "frames": ["den"]}]}`,
		"unknown frame":   `{` + base + `, "trustedAuthServIds": ["mx"], "senders": [{"address": "a@b.example", "frames": ["attic"]}]}`,
		"no manager":      `{` + base + `, "trustedAuthServIds": ["mx"], "senders": [{"address": "a@b.example", "frames": ["garage"]}]}`,
		"bad sender":      `{` + base + `, "trustedAuthServIds": ["mx"], "senders": [{"address": "family", "frames": ["den"]}]}`,
		"duplicate":       `{` + base + `, "trustedAuthServIds": ["mx"], "senders": [{"address": "a@b.example", "frames": ["den"]}, {"address": "A@b.example", "frames": ["den"]}]}`,
		"hidden folder":   `{` + base + `, "trustedAuthServIds": ["mx"], "albumFolder": ".mail", "senders": [{"address": "a@b.example", "frames": ["den"]}]}`,
		"plain text imap": `{"imap": {"address": "imap.example.net:143", "security": "none", "username": "u", "passwordFile": "/p"}, "allowUnauthenticatedSenders": true, "senders": []}`,
		"unknown field":   `{` + base + `, "trustedAuthServIds": ["mx"], "sender": [], "senders": [{"address": "a@b.example", "frames": ["den"]}]}`,
	}
	for name, content := range tests {
		t.Run(name, func(t *testing.T) {
			path := writeFile(t, filepath.Join(t.TempDir(), "config.json"), content)
			if _, err := loadConfig(path); err == nil {
				t.Error("expected a validation error")
			} else if strings.Contains(err.Error(), "invalid character") {
				t.Errorf("test JSON is malformed: %v", err)
			}
		})
	}
}
