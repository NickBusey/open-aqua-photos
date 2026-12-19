package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"path"
	"strings"
	"time"
	"unicode"

	"github.com/emersion/go-message"
	_ "github.com/emersion/go-message/charset"
	"github.com/emersion/go-message/mail"
	_ "golang.org/x/image/webp"
)

// photoLimit matches the frame manager's upload limit.
const photoLimit = 64 << 20

var photoExtensions = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
}

type photo struct {
	name string // album path on the frame
	data []byte
}

type parsedMessage struct {
	from        string
	fromName    string
	authHeaders []string
	messageID   string
	date        time.Time
	photos      []photo
	skipped     []string
}

// parseMessage reads the sender and the photo attachments of one RFC 5322 message.
func parseMessage(raw []byte, received time.Time, albumFolder string, minimumEdge int) (*parsedMessage, error) {
	reader, err := mail.CreateReader(bytes.NewReader(raw))
	if err != nil && !message.IsUnknownCharset(err) {
		return nil, fmt.Errorf("read message: %w", err)
	}
	defer reader.Close()

	parsed := &parsedMessage{authHeaders: reader.Header.Values("Authentication-Results")}
	from, err := reader.Header.AddressList("From")
	if err != nil || len(from) != 1 {
		return nil, errors.New("the message must have exactly one From address")
	}
	parsed.from = strings.ToLower(from[0].Address)
	parsed.fromName = from[0].Name
	parsed.messageID, _ = reader.Header.MessageID()
	parsed.date, err = reader.Header.Date()
	if err != nil || parsed.date.IsZero() {
		parsed.date = received
	}

	names := make(map[string]bool)
	for index := 0; ; index++ {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil && !message.IsUnknownCharset(err) {
			if message.IsUnknownEncoding(err) {
				parsed.skipped = append(parsed.skipped, fmt.Sprintf("part %d: %v", index+1, err))
				continue
			}
			return nil, fmt.Errorf("read message part %d: %w", index+1, err)
		}
		filename, mediaType := partDetails(part.Header)
		if !strings.HasPrefix(mediaType, "image/") && !(filename != "" && looksLikePhotoName(filename)) {
			continue
		}
		label := filename
		if label == "" {
			label = fmt.Sprintf("inline image %d", index+1)
		}
		data, err := io.ReadAll(io.LimitReader(part.Body, photoLimit+1))
		if err != nil {
			parsed.skipped = append(parsed.skipped, fmt.Sprintf("%s: %v", label, err))
			continue
		}
		if len(data) > photoLimit {
			parsed.skipped = append(parsed.skipped, label+": larger than the 64 MiB upload limit")
			continue
		}
		extension, ok := photoExtensions[http.DetectContentType(data)]
		if !ok {
			parsed.skipped = append(parsed.skipped, label+": not a JPEG, PNG, or WebP photo")
			continue
		}
		config, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			parsed.skipped = append(parsed.skipped, label+": the image could not be read")
			continue
		}
		if max(config.Width, config.Height) < minimumEdge {
			parsed.skipped = append(parsed.skipped, fmt.Sprintf("%s: %d×%d is smaller than %d pixels, likely a signature or logo",
				label, config.Width, config.Height, minimumEdge))
			continue
		}
		name := albumName(albumFolder, parsed.date, filename, extension, data)
		if names[name] {
			continue
		}
		names[name] = true
		parsed.photos = append(parsed.photos, photo{name: name, data: data})
	}
	return parsed, nil
}

func partDetails(header mail.PartHeader) (filename, mediaType string) {
	var fields message.Header
	switch h := header.(type) {
	case *mail.AttachmentHeader:
		fields = h.Header
	case *mail.InlineHeader:
		fields = h.Header
	}
	mediaType, _, _ = fields.ContentType()
	// Inline photos often carry a filename too.
	filename, _ = (&mail.AttachmentHeader{Header: fields}).Filename()
	return filename, strings.ToLower(mediaType)
}

func looksLikePhotoName(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".webp":
		return true
	}
	return false
}

// albumName builds a stable name, so a retried upload finds its earlier copy rather than adding another.
// Names start with the sent date, so folder order is chronological.
func albumName(folder string, sent time.Time, original, extension string, data []byte) string {
	digest := sha256.Sum256(data)
	original = path.Base(strings.ReplaceAll(original, "\\", "/"))
	if original == "." || original == "/" {
		original = ""
	}
	stem := strings.TrimSuffix(original, path.Ext(original))
	stem = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r), r == '-', r == '_':
			return r
		case unicode.IsSpace(r), r == '.', r == '(', r == ')':
			return ' '
		}
		return '-'
	}, stem)
	stem = truncateRunes(strings.Join(strings.Fields(stem), " "), 60)
	if stem == "" {
		stem = "Photo"
	}
	name := fmt.Sprintf("%s %s %s%s", sent.Format("2006-01-02"), stem, hex.EncodeToString(digest[:3]), extension)
	if folder != "" {
		name = folder + "/" + name
	}
	return name
}
