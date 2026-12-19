package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
	"time"
)

func encodedImage(t *testing.T, width, height int, format string) []byte {
	t.Helper()
	var out bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	var err error
	if format == "png" {
		err = png.Encode(&out, img)
	} else {
		err = jpeg.Encode(&out, img, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

type attachment struct {
	contentType, disposition, filename string
	data                               []byte
}

func buildMessage(from string, authResults []string, attachments ...attachment) []byte {
	var b strings.Builder
	for _, header := range authResults {
		fmt.Fprintf(&b, "Authentication-Results: %s\r\n", header)
	}
	fmt.Fprintf(&b, "From: %s\r\nTo: frames@example.net\r\nSubject: Photos\r\n", from)
	b.WriteString("Date: Fri, 18 Dec 2026 09:30:00 -0700\r\nMessage-ID: <abc@family.example>\r\n")
	b.WriteString("MIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=XYZ\r\n\r\n")
	b.WriteString("--XYZ\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nHere you go!\r\n")
	for _, a := range attachments {
		fmt.Fprintf(&b, "--XYZ\r\nContent-Type: %s\r\nContent-Transfer-Encoding: base64\r\n", a.contentType)
		if a.disposition != "" {
			fmt.Fprintf(&b, "Content-Disposition: %s; filename=\"%s\"\r\n", a.disposition, a.filename)
		}
		b.WriteString("\r\n")
		encoded := base64.StdEncoding.EncodeToString(a.data)
		for len(encoded) > 76 {
			b.WriteString(encoded[:76] + "\r\n")
			encoded = encoded[76:]
		}
		b.WriteString(encoded + "\r\n")
	}
	b.WriteString("--XYZ--\r\n")
	return []byte(b.String())
}

func TestParseMessage(t *testing.T) {
	photoData := encodedImage(t, 1200, 900, "jpeg")
	raw := buildMessage(`"Grandma Jo" <Gran@Family.Example>`, []string{"mx.example.net; dmarc=pass", "attacker; dmarc=pass"},
		attachment{"image/jpeg", "attachment", "IMG_1234 (1).JPG", photoData},
		attachment{"image/jpeg", "attachment", "IMG_1234 (1).JPG", photoData},
		attachment{"image/png", "inline", "logo.png", encodedImage(t, 120, 40, "png")},
		attachment{"image/png", "inline", "screenshot.png", encodedImage(t, 640, 900, "png")},
		attachment{"image/heic", "attachment", "IMG_5678.HEIC", []byte("\x00\x00\x00\x18ftypheic not really")},
		attachment{"application/pdf", "attachment", "menu.pdf", []byte("%PDF-1.4")},
		attachment{"application/octet-stream", "attachment", "fake.jpg", []byte("not a photo")},
	)
	parsed, err := parseMessage(raw, time.Now(), "Email", 600)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.from != "gran@family.example" || parsed.fromName != "Grandma Jo" {
		t.Errorf("from = %q %q", parsed.from, parsed.fromName)
	}
	if len(parsed.authHeaders) != 2 || !strings.HasPrefix(parsed.authHeaders[0], "mx.example.net") {
		t.Errorf("Authentication-Results must be top first: %q", parsed.authHeaders)
	}
	var names []string
	for _, p := range parsed.photos {
		names = append(names, p.name)
		if !validAlbumPath(p.name) {
			t.Errorf("invalid album path %q", p.name)
		}
	}
	if len(names) != 2 || !strings.HasPrefix(names[0], "Email/2026-12-18 IMG_1234 1 ") || !strings.HasSuffix(names[0], ".jpg") ||
		!strings.HasPrefix(names[1], "Email/2026-12-18 screenshot ") || !strings.HasSuffix(names[1], ".png") {
		t.Errorf("photos = %q", names)
	}
	if len(parsed.skipped) != 3 {
		t.Errorf("skipped = %q", parsed.skipped)
	}

	again, _ := parseMessage(raw, time.Now(), "Email", 600)
	if again.photos[0].name != parsed.photos[0].name {
		t.Error("album names must be stable so retries do not duplicate photos")
	}
}

func TestParseMessageNeedsOneSender(t *testing.T) {
	raw := buildMessage("a@family.example, b@family.example", nil)
	if _, err := parseMessage(raw, time.Now(), "", 0); err == nil {
		t.Error("expected an error for two From addresses")
	}
}

func TestAlbumName(t *testing.T) {
	sent := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	tests := map[string]string{
		"":                       "2026-01-02 Photo ",
		"../../.hidden.jpg":      "2026-01-02 hidden ",
		"Beach day! 🌊.jpeg":      "2026-01-02 Beach day- - ",
		"a\x00b/c\\d.png":        "2026-01-02 d ",
		strings.Repeat("x", 100): "2026-01-02 " + strings.Repeat("x", 60) + " ",
	}
	for original, prefix := range tests {
		name := albumName("", sent, original, ".jpg", []byte("data"))
		if !strings.HasPrefix(name, prefix) || !validAlbumPath(name) {
			t.Errorf("albumName(%q) = %q, want prefix %q", original, name, prefix)
		}
	}
}
