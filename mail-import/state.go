package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// state remembers how far the mailbox has been read, so restarts neither repeat nor miss messages.
// Every UID up to LastUID has been handled, apart from the messages in Retries.
type state struct {
	Mailbox     string                 `json:"mailbox"`
	UIDValidity uint32                 `json:"uidValidity"`
	LastUID     uint32                 `json:"lastUid"`
	Retries     map[uint32]*retryEntry `json:"retries,omitempty"`

	path string
}

// retryEntry is a message whose photos have not reached every frame yet.
type retryEntry struct {
	Frames      []string  `json:"frames"`
	FirstTried  time.Time `json:"firstTried"`
	NextAttempt time.Time `json:"nextAttempt"`
	Attempts    int       `json:"attempts"`
}

func loadState(path string) (*state, error) {
	s := &state{path: path}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, s); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *state) save() error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".state-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err = file.Write(append(data, '\n')); err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(file.Name(), s.path)
}

// retryDelay backs off from one minute to one hour.
func retryDelay(attempts int) time.Duration {
	delay := time.Minute << min(attempts, 6)
	return min(delay, time.Hour)
}
