package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"strings"
	"time"
)

const legacyAlbum = "/storage/emulated/0/CloudAlbum"

func legacyUploaders(data io.Reader) (map[string]string, error) {
	senders := make(map[string]string)
	conflicts := make(map[string]bool)
	scanner := bufio.NewScanner(data)
	scanner.Buffer(make([]byte, 4096), 256<<10)
	for scanner.Scan() {
		file, description, ok := strings.Cut(scanner.Text(), ", description=")
		if !ok || !strings.HasPrefix(file, "Row: ") {
			continue
		}
		_, name, ok := strings.Cut(file, " _data="+legacyAlbum+"/")
		if !ok || !validPhoto(name) || conflicts[name] {
			continue
		}
		var sender struct {
			ID       int64  `json:"sender_id"`
			Name     string `json:"sender_name"`
			Nickname string `json:"sender_nickname"`
			Remark   string `json:"sender_remarkname"`
		}
		if json.Unmarshal([]byte(description), &sender) != nil || sender.ID <= 0 {
			continue
		}
		for _, candidate := range []string{sender.Nickname, sender.Remark, sender.Name} {
			credit := strings.TrimSpace(candidate)
			if credit == "" || !validDisplayText(credit, 80) {
				continue
			}
			if previous := senders[name]; previous != "" && previous != credit {
				delete(senders, name)
				conflicts[name] = true
			} else {
				senders[name] = credit
			}
			break
		}
	}
	return senders, scanner.Err()
}

func (m *manager) recoverLegacyUploaders(ctx context.Context) (int, error) {
	if _, err := m.root.Stat("CloudPhotoFrame"); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	source, err := os.OpenRoot(legacyAlbum)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	defer source.Close()
	senders, err := queryLegacyUploaders(ctx)
	if err != nil {
		return 0, err
	}
	copies := m.importedCopies()
	sourceNames := make(map[string]int)
	for original := range senders {
		sourceNames[path.Base(original)]++
	}
	count, failed := 0, 0
	for original, uploader := range senders {
		if ctx.Err() != nil {
			return count, ctx.Err()
		}
		candidates := copies[path.Base(original)]
		if sourceNames[path.Base(original)] > 1 {
			candidates = []string{path.Join("CloudPhotoFrame", original)}
		}
		for _, photo := range candidates {
			restored, err := m.creditLegacyPhoto(source, original, photo, uploader)
			if err != nil {
				failed++
			}
			if restored {
				count++
			}
		}
	}
	if failed > 0 {
		return count, fmt.Errorf("restored %d CloudPhotoFrame uploader credits, with %d errors", count, failed)
	}
	return count, nil
}

func queryLegacyUploaders(ctx context.Context) (map[string]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "/system/bin/sh", "/system/bin/content", "query",
		"--uri", "content://media/external/images/media", "--projection", "_data:description",
		"--where", "_data LIKE '"+legacyAlbum+"/%'")
	rows, err := command.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := command.Start(); err != nil {
		return nil, fmt.Errorf("query CloudPhotoFrame uploader records: %w", err)
	}
	limited := &io.LimitedReader{R: rows, N: 16 << 20}
	senders, err := legacyUploaders(limited)
	if err != nil || limited.N == 0 {
		cancel()
	}
	waitErr := command.Wait()
	if err != nil {
		return nil, fmt.Errorf("read CloudPhotoFrame uploader records: %w", err)
	}
	if limited.N == 0 {
		return nil, errors.New("CloudPhotoFrame uploader query exceeded the expected size")
	}
	if waitErr != nil {
		return nil, fmt.Errorf("CloudPhotoFrame uploader query did not finish: %w", waitErr)
	}
	return senders, nil
}

func (m *manager) importedCopies() map[string][]string {
	results := make(map[string][]string)
	_ = fs.WalkDir(m.root.FS(), "CloudPhotoFrame", func(photo string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() && strings.HasPrefix(entry.Name(), ".") {
			return fs.SkipDir
		}
		if entry.Type().IsRegular() && validPhoto(photo) {
			results[entry.Name()] = append(results[entry.Name()], photo)
		}
		return nil
	})
	return results
}

func (m *manager) creditLegacyPhoto(source *os.Root, original, photo, uploader string) (bool, error) {
	stock, err := source.Lstat(original)
	if err != nil || !stock.Mode().IsRegular() {
		return false, nil
	}
	m.photo.Lock()
	defer m.photo.Unlock()
	copy, err := m.root.Lstat(photo)
	if err != nil || !copy.Mode().IsRegular() || copy.Size() != stock.Size() {
		return false, nil
	}
	if _, err := m.root.Lstat(photoInfoPath(photo)); !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	if copy.ModTime().Unix() != stock.ModTime().Unix() {
		matches, err := copiesMatch(source, original, m.root, photo)
		if err != nil || !matches {
			return false, err
		}
	}
	if err := m.recordUploader(photo, photo, uploader); err != nil {
		return false, err
	}
	return true, nil
}

func copiesMatch(source *os.Root, sourcePath string, album *os.Root, photoPath string) (bool, error) {
	from, err := source.Open(sourcePath)
	if err != nil {
		return false, err
	}
	defer from.Close()
	to, err := album.Open(photoPath)
	if err != nil {
		return false, err
	}
	defer to.Close()
	var sourceBytes, photoBytes [32 << 10]byte
	for {
		n, sourceErr := io.ReadFull(from, sourceBytes[:])
		if sourceErr != nil && sourceErr != io.EOF && sourceErr != io.ErrUnexpectedEOF {
			return false, sourceErr
		}
		copied, photoErr := io.ReadFull(to, photoBytes[:])
		if photoErr != nil && photoErr != io.EOF && photoErr != io.ErrUnexpectedEOF {
			return false, photoErr
		}
		if n != copied || !bytes.Equal(sourceBytes[:n], photoBytes[:copied]) {
			return false, nil
		}
		if sourceErr != nil {
			return photoErr != nil, nil
		}
	}
}
