package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

type albumPage struct {
	Photos []struct {
		Path        string `json:"path"`
		Name        string `json:"name"`
		PreviewURL  string `json:"previewUrl,omitempty"`
		PreviewData []byte `json:"previewData,omitempty"`
	} `json:"photos"`
	Total int `json:"total"`
}

// Photos lists one page of the active album on a configured frame.
func (s *FrameService) Photos(ctx context.Context, host string, offset, limit int) (albumPage, error) {
	frame, err := s.findFrame(host)
	if err != nil {
		return albumPage{}, err
	}
	query := url.Values{"offset": {strconv.Itoa(max(0, offset))}, "limit": {strconv.Itoa(min(max(1, limit), 24))}}
	reply, err := fetchFrameMedia(ctx, frame, "photos", query, "", 512<<10)
	if err != nil {
		return albumPage{}, err
	}
	var page albumPage
	if err := json.Unmarshal(reply.body, &page); err != nil {
		return albumPage{}, fmt.Errorf("read frame album: %w", err)
	}
	return page, nil
}

type mediaReply struct {
	body []byte
	etag string
	code int
	url  string
}

func readFrameMedia(ctx context.Context, frame Frame, endpoint string, query url.Values, etag string, limit int64) (mediaReply, error) {
	reply, err := fetchFrameAPI(ctx, frame, endpoint, query, etag)
	if err != nil {
		return mediaReply{}, err
	}
	defer reply.Body.Close()
	result := mediaReply{etag: reply.Header.Get("ETag"), code: reply.StatusCode, url: frame.APIURL}
	if result.code == http.StatusNotModified && etag != "" {
		return result, nil
	}
	if reply.StatusCode != http.StatusOK {
		return result, fmt.Errorf("frame media API returned %s", reply.Status)
	}
	result.body, err = io.ReadAll(io.LimitReader(reply.Body, limit+1))
	if err != nil {
		return result, fmt.Errorf("download frame media: %w", err)
	}
	if int64(len(result.body)) > limit {
		return result, fmt.Errorf("frame media exceeded its size limit")
	}
	if endpoint == "photos/thumbnail" && (reply.Header.Get("Content-Type") != "image/jpeg" || !isJPEG(result.body)) {
		return result, fmt.Errorf("the frame did not return a complete thumbnail")
	}
	return result, nil
}

func isJPEG(data []byte) bool {
	return bytes.HasPrefix(data, []byte{0xff, 0xd8}) && bytes.HasSuffix(data, []byte{0xff, 0xd9})
}

func fetchFrameMedia(ctx context.Context, frame Frame, endpoint string, query url.Values, etag string, limit int64) (mediaReply, error) {
	reply, err := readFrameMedia(ctx, frame, endpoint, query, etag, limit)
	if err == nil || frame.APIFallbackURL == "" || ctx.Err() != nil || reply.code == http.StatusNotFound || reply.code == http.StatusUnprocessableEntity {
		return reply, err
	}
	frame.APIURL = frame.APIFallbackURL
	fallback, fallbackErr := readFrameMedia(ctx, frame, endpoint, query, etag, limit)
	if fallbackErr != nil {
		return fallback, fmt.Errorf("%v. Alternate address: %w", err, fallbackErr)
	}
	return fallback, nil
}

func (s *FrameService) assets(frontend http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/_frame/thumbnail" && r.URL.Path != "/_frame/photo" {
			frontend.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		frame, err := s.findFrame(r.URL.Query().Get("host"))
		if err != nil || frame.APIURL == "" {
			http.NotFound(w, r)
			return
		}
		query := url.Values{"path": {r.URL.Query().Get("path")}}
		if r.URL.Path == "/_frame/photo" {
			serveFramePhoto(w, r, frame, query)
			return
		}
		limit := int64(256 << 10)
		if r.URL.Query().Get("size") == "preview" {
			query.Set("size", "preview")
			limit = 4096
		}
		reply, err := s.thumbnails.fetch(r.Context(), frame, query, limit)
		if err != nil {
			http.Error(w, "Frame thumbnail unavailable", http.StatusBadGateway)
			return
		}
		w.Header().Set("ETag", reply.etag)
		w.Header().Set("Cache-Control", "private, no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Type", "image/jpeg")
		http.ServeContent(w, r, "thumbnail.jpg", time.Time{}, bytes.NewReader(reply.body))
	})
}

func serveFramePhoto(w http.ResponseWriter, r *http.Request, frame Frame, query url.Values) {
	reply, err := fetchFrameAPI(r.Context(), frame, "photos/file", query, "")
	if frame.APIFallbackURL != "" && r.Context().Err() == nil &&
		(err != nil || (reply.StatusCode != http.StatusOK && reply.StatusCode != http.StatusNotFound)) {
		if reply != nil {
			reply.Body.Close()
		}
		frame.APIURL = frame.APIFallbackURL
		reply, err = fetchFrameAPI(r.Context(), frame, "photos/file", query, "")
	}
	if err != nil {
		http.Error(w, "Frame photo unavailable", http.StatusBadGateway)
		return
	}
	defer reply.Body.Close()
	if reply.StatusCode == http.StatusNotFound {
		http.NotFound(w, r)
		return
	}
	kind := reply.Header.Get("Content-Type")
	if reply.StatusCode != http.StatusOK || (kind != "image/jpeg" && kind != "image/png" && kind != "image/webp") {
		http.Error(w, "Frame photo unavailable", http.StatusBadGateway)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Type", kind)
	if reply.ContentLength >= 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(reply.ContentLength, 10))
	}
	_, _ = io.Copy(w, reply.Body)
}
