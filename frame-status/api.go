package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var frameTransports sync.Map

func frameTransport(caFile string) (*http.Transport, error) {
	var pem []byte
	if caFile != "" {
		var err error
		pem, err = frameFile(caFile)
		if err != nil {
			return nil, fmt.Errorf("read frame certificate authority: %w", err)
		}
	}
	key := struct {
		custom bool
		digest [sha256.Size]byte
	}{caFile != "", sha256.Sum256(pem)}
	if transport, ok := frameTransports.Load(key); ok {
		return transport.(*http.Transport), nil
	}

	var roots *x509.CertPool
	if caFile != "" {
		roots = x509.NewCertPool()
		if !roots.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("the frame certificate authority is invalid")
		}
	}
	transport, _ := frameTransports.LoadOrStore(key, &http.Transport{
		TLSClientConfig:     &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
		ForceAttemptHTTP2:   true,
		MaxIdleConns:        12,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     25 * time.Second,
	})
	return transport.(*http.Transport), nil
}

func frameFile(name string) ([]byte, error) {
	if strings.HasPrefix(name, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		name = filepath.Join(home, name[2:])
	}
	return os.ReadFile(name)
}

func apiStatus(ctx context.Context, frame Frame) FrameStatus {
	status, err := fetchFrameStatus(ctx, frame)
	if err != nil {
		if frame.APIFallbackURL != "" && ctx.Err() == nil {
			fallback := frame
			fallback.APIURL = frame.APIFallbackURL
			if recovered, secondErr := fetchFrameStatus(ctx, fallback); secondErr == nil {
				recovered.ManagerURL = fallback.APIURL
				return recovered
			} else {
				return FrameStatus{Error: fmt.Sprintf("%v. Alternate address: %v", err, secondErr)}
			}
		}
		return FrameStatus{Error: err.Error()}
	}
	status.ManagerURL = frame.APIURL
	return status
}

func fetchFrameStatus(ctx context.Context, frame Frame) (FrameStatus, error) {
	reply, err := fetchFrameAPI(ctx, frame, "status", nil, "")
	if err != nil {
		return FrameStatus{}, err
	}
	defer reply.Body.Close()
	if reply.StatusCode != http.StatusOK {
		return FrameStatus{}, fmt.Errorf("frame API returned %s", reply.Status)
	}
	var document struct {
		FrameStatus
		APIVersion int `json:"apiVersion"`
	}
	if err := json.NewDecoder(io.LimitReader(reply.Body, 64<<10)).Decode(&document); err != nil {
		return FrameStatus{}, fmt.Errorf("read frame API status: %w", err)
	}
	if document.APIVersion != 1 {
		return FrameStatus{}, fmt.Errorf("unsupported frame API version %d", document.APIVersion)
	}
	return document.FrameStatus, nil
}

func fetchFrameAPI(ctx context.Context, frame Frame, endpoint string, query url.Values, etag string) (*http.Response, error) {
	return requestFrameAPI(ctx, frame, http.MethodGet, endpoint, query, etag, nil)
}

func requestFrameAPI(ctx context.Context, frame Frame, method, endpoint string, query url.Values, etag string, body io.Reader) (*http.Response, error) {
	base, err := url.Parse(frame.APIURL)
	if err != nil || base.Host == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return nil, fmt.Errorf("invalid frame management URL")
	}
	ip := net.ParseIP(base.Hostname())
	if base.Scheme != "https" && !(base.Scheme == "http" && ip != nil && ip.IsLoopback()) {
		return nil, fmt.Errorf("frame management requires HTTPS")
	}
	secret, err := frameFile(frame.APITokenFile)
	if err != nil {
		return nil, fmt.Errorf("read frame API password: %w", err)
	}
	transport, err := frameTransport(frame.APICAFile)
	if err != nil {
		return nil, err
	}

	client := &http.Client{
		Transport: transport, Timeout: 8 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	if endpoint == "photos/thumbnail" {
		client.Timeout = 25 * time.Second
	}
	if endpoint == "photos/file" || endpoint == "photos/motion" {
		client.Timeout = 2 * time.Minute
	}
	if method == http.MethodPost || (method == http.MethodPut && endpoint == "settings") {
		client.Timeout = 26 * time.Second
	}
	target := base.JoinPath("api/v1", endpoint)
	target.RawQuery = query.Encode()
	request, err := http.NewRequestWithContext(ctx, method, target.String(), body)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(secret)))
	if body != nil {
		contentType := "application/json"
		if method == http.MethodPut && (endpoint == "photos/file" || endpoint == "photos/motion") {
			contentType = "application/octet-stream"
		}
		request.Header.Set("Content-Type", contentType)
	}
	if etag != "" {
		request.Header.Set("If-None-Match", etag)
	}
	reply, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("connect to the frame API: %w", err)
	}
	return reply, nil
}
