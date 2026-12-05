package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

const thumbnailFreshness = 45 * time.Second
const thumbnailCacheEntries = 768

type frameThumbnailCache struct {
	dir    string
	mu     sync.Mutex
	writes int
}

func (c *frameThumbnailCache) fetch(ctx context.Context, frame Frame, query url.Values, limit int64) (mediaReply, error) {
	if c == nil {
		return fetchFrameMedia(ctx, frame, "photos/thumbnail", query, "", limit)
	}
	key := sha256.Sum256([]byte(frame.Host + "\x00" + frame.APIURL + "\x00" + frame.APIFallbackURL + "\x00" +
		frame.APICAFile + "\x00" + frame.APITokenFile + "\x00" + query.Encode()))
	file := filepath.Join(c.dir, fmt.Sprintf("%x.thumb", key))
	var cached mediaReply
	if info, err := os.Stat(file); err == nil && info.Size() <= limit+256 {
		if data, err := os.ReadFile(file); err == nil && int64(len(data)) <= limit+256 {
			etag, body, found := bytes.Cut(data, []byte{'\n'})
			if found && int64(len(body)) <= limit && isJPEG(body) {
				cached = mediaReply{etag: string(etag), body: body}
				if time.Since(info.ModTime()) < thumbnailFreshness {
					return cached, nil
				}
			}
		}
	}
	reply, err := fetchFrameMedia(ctx, frame, "photos/thumbnail", query, cached.etag, limit)
	switch {
	case reply.code == http.StatusNotFound || reply.code == http.StatusUnprocessableEntity:
		_ = os.Remove(file)
	case err != nil && cached.body != nil && reply.code == 0:
		return cached, nil
	case err == nil && reply.code == http.StatusNotModified:
		now := time.Now()
		_ = os.Chtimes(file, now, now)
		return cached, nil
	case err == nil:
		c.save(file, reply)
	}
	return reply, err
}

func (c *frameThumbnailCache) save(file string, reply mediaReply) {
	if err := os.MkdirAll(c.dir, 0700); err != nil {
		return
	}
	local, err := os.CreateTemp(c.dir, ".thumbnail-*")
	if err != nil {
		return
	}
	defer os.Remove(local.Name())
	_, err = fmt.Fprintf(local, "%s\n", reply.etag)
	if err == nil {
		_, err = local.Write(reply.body)
	}
	if closeErr := local.Close(); err == nil {
		err = closeErr
	}
	if err != nil || os.Rename(local.Name(), file) != nil {
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.writes++
	if c.writes == 1 || c.writes%64 == 0 {
		c.prune()
	}
}

func (c *frameThumbnailCache) prune() {
	entries, err := os.ReadDir(c.dir)
	if err != nil || len(entries) <= thumbnailCacheEntries {
		return
	}
	var thumbnails []os.FileInfo
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) == ".thumb" && entry.Type().IsRegular() {
			if info, err := entry.Info(); err == nil {
				thumbnails = append(thumbnails, info)
			}
		}
	}
	sort.Slice(thumbnails, func(i, j int) bool { return thumbnails[i].ModTime().Before(thumbnails[j].ModTime()) })
	for _, old := range thumbnails[:max(0, len(thumbnails)-thumbnailCacheEntries)] {
		_ = os.Remove(filepath.Join(c.dir, old.Name()))
	}
}
