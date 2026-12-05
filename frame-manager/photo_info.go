package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"io/fs"
	"path"
)

func photoInfoPath(photo string) string {
	return path.Join(path.Dir(photo), ".aqua-info", path.Base(photo))
}

func (m *manager) recordUploader(stagedPhoto, photo, uploader string) error {
	infoPath := photoInfoPath(photo)
	if uploader == "" {
		err := m.root.Remove(infoPath)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	info, err := m.root.Stat(stagedPhoto)
	if err != nil {
		return err
	}
	record := struct {
		Uploader string `json:"uploader"`
		Size     int64  `json:"size"`
		Modified int64  `json:"modified"`
	}{uploader, info.Size(), info.ModTime().Unix()}
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	dir := path.Dir(infoPath)
	if err := m.root.MkdirAll(dir, 0755); err != nil {
		return err
	}
	temp := path.Join(dir, ".upload-"+rand.Text())
	if err := m.root.WriteFile(temp, data, 0644); err != nil {
		_ = m.root.Remove(temp)
		return err
	}
	defer m.root.Remove(temp)
	return m.root.Rename(temp, infoPath)
}

func (m *manager) movePhotoWithCompanions(from, to string) error {
	if from == to {
		return m.movePhoto(from, to)
	}
	motion, err := m.motionExtension(from)
	if err != nil {
		return err
	}
	if existing, err := m.motionExtension(to); err != nil {
		return err
	} else if existing != "" {
		return fs.ErrExist
	}

	type move struct{ from, to string }
	var moves []move
	if motion != "" {
		moves = append(moves, move{from + motion, to + motion})
	}
	infoFrom, infoTo := photoInfoPath(from), photoInfoPath(to)
	if _, err := m.root.Lstat(infoFrom); err == nil {
		moves = append(moves, move{infoFrom, infoTo})
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	moves = append(moves, move{from, to})
	for i, file := range moves {
		if err := m.movePhoto(file.from, file.to); err != nil {
			for j := i - 1; j >= 0; j-- {
				err = errors.Join(err, m.movePhoto(moves[j].to, moves[j].from))
			}
			return err
		}
	}
	return nil
}
