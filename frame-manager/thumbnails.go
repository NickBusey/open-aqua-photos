package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/disintegration/imaging"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	thumbnailEdge  = 384
	previewEdge    = 48
	maxPreviewSize = 4096
	maxImagePixels = 48_000_000
)

type thumbnailCache struct {
	dir  string
	slot chan struct{}
}

func (c *thumbnailCache) filename(location string) string {
	key := sha256.Sum256([]byte(location))
	return filepath.Join(c.dir, fmt.Sprintf("%x.thumb", key))
}

func (c *thumbnailCache) remove(location string) {
	filename := c.filename(location)
	_ = os.Remove(filename)
	_ = os.Remove(filename + ".preview")
}

func readThumbnail(filename string, version [sha256.Size]byte, limit int64) []byte {
	file, err := os.Open(filename)
	if err != nil {
		return nil
	}
	defer file.Close()
	var stored [sha256.Size]byte
	if _, err := io.ReadFull(file, stored[:]); err != nil || stored != version {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil
	}
	return data
}

func (c *thumbnailCache) save(filename string, version [sha256.Size]byte, data []byte) error {
	if err := os.MkdirAll(c.dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(c.dir, ".thumbnail-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err = file.Write(version[:]); err == nil {
		_, err = file.Write(data)
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(file.Name(), filename)
}

func thumbnailVersion(info fs.FileInfo) [sha256.Size]byte {
	// Bump the version when changing the size, quality, or encoding.
	return sha256.Sum256(fmt.Appendf(nil, "jpeg-v1/%d/%d", info.Size(), info.ModTime().UnixNano()))
}

func previewVersion(version [sha256.Size]byte) [sha256.Size]byte {
	return sha256.Sum256(append([]byte("preview-v1/"), version[:]...))
}

func serveThumbnail(w http.ResponseWriter, r *http.Request, version [sha256.Size]byte, data io.ReadSeeker) {
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("ETag", fmt.Sprintf(`"%x"`, version))
	http.ServeContent(w, r, "thumbnail.jpg", time.Time{}, data)
}

func (m *manager) thumbnail(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("path")
	if !validPhoto(name) {
		http.Error(w, "Invalid photo path", http.StatusBadRequest)
		return
	}
	c := m.thumbs
	if c == nil {
		http.Error(w, "Thumbnails unavailable", http.StatusServiceUnavailable)
		return
	}
	location := photoLocation(r, name)
	file, info, err := m.openPhoto(location)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	preview := r.URL.Query().Get("size") == "preview"
	data, version, err := m.photoThumbnail(r.Context(), file, info, location, preview)
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		http.Error(w, "This photo could not be previewed", http.StatusUnprocessableEntity)
		return
	}
	serveThumbnail(w, r, version, bytes.NewReader(data))
}

func (m *manager) photoThumbnail(ctx context.Context, file io.ReadSeeker, info fs.FileInfo, location string, preview bool) ([]byte, [sha256.Size]byte, error) {
	c := m.thumbs
	filename, version := c.filename(location), thumbnailVersion(info)
	tinyVersion := previewVersion(version)
	target, stamp, limit := filename, version, int64(256<<10)
	if preview {
		target, stamp, limit = filename+".preview", tinyVersion, maxPreviewSize
	}
	if data := readThumbnail(target, stamp, limit); len(data) > 0 {
		return data, stamp, nil
	}
	select {
	case c.slot <- struct{}{}:
	case <-ctx.Done():
		return nil, stamp, ctx.Err()
	}
	// Release the decoder before sending the image over the network.
	defer func() { <-c.slot }()
	if data := readThumbnail(target, stamp, limit); len(data) > 0 {
		return data, stamp, nil
	}
	var source image.Image
	var err error
	if preview {
		if cached := readThumbnail(filename, version, 256<<10); len(cached) > 0 {
			source, _ = jpeg.Decode(bytes.NewReader(cached))
		}
	}
	var full []byte
	if source == nil {
		source, err = decodeThumbnailSource(file)
		if err != nil {
			return nil, stamp, err
		}
		full, err = renderThumbnail(source, thumbnailEdge, 76)
		if err != nil {
			return nil, stamp, err
		}
	}
	tiny, err := renderThumbnail(source, previewEdge, 38)
	if err != nil {
		return nil, stamp, err
	}

	m.photo.Lock()
	if current, err := m.root.Stat(location); err == nil && os.SameFile(info, current) && thumbnailVersion(current) == version {
		if full != nil {
			if err := c.save(filename, version, full); err != nil {
				log.Printf("could not store thumbnail: %v", err)
			}
		}
		if err := c.save(filename+".preview", tinyVersion, tiny); err != nil {
			log.Printf("could not store preview: %v", err)
		}
	}
	m.photo.Unlock()
	if preview {
		return tiny, stamp, nil
	}
	return full, stamp, nil
}

func decodeThumbnailSource(file io.ReadSeeker) (image.Image, error) {
	config, format, err := image.DecodeConfig(file)
	if err != nil {
		return nil, err
	}
	if config.Width <= 0 || config.Height <= 0 || config.Width > maxImagePixels/config.Height {
		return nil, fmt.Errorf("photo exceeds the thumbnail size limit")
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	if format == "jpeg" {
		return imaging.Decode(file, imaging.AutoOrientation(true))
	}
	source, _, err := image.Decode(file)
	return source, err
}

func renderThumbnail(source image.Image, edge, quality int) ([]byte, error) {
	bounds := source.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if longest := max(width, height); longest > edge {
		width = max(1, width*edge/longest)
		height = max(1, height*edge/longest)
	}
	thumbnail := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(thumbnail, thumbnail.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.ApproxBiLinear.Scale(thumbnail, thumbnail.Bounds(), source, bounds, draw.Over, nil)
	var result bytes.Buffer
	err := jpeg.Encode(&result, thumbnail, &jpeg.Options{Quality: quality})
	return result.Bytes(), err
}
