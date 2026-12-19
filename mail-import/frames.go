package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// permanentError marks a photo the frame refused, which a retry would not fix.
type permanentError struct{ error }

type frameClient struct {
	mu         sync.Mutex
	transports map[string]*http.Transport
}

func (fc *frameClient) transport(caFile string) (*http.Transport, error) {
	fc.mu.Lock()
	defer fc.mu.Unlock()
	if transport, ok := fc.transports[caFile]; ok {
		return transport, nil
	}
	var roots *x509.CertPool
	if caFile != "" {
		pem, err := os.ReadFile(caFile)
		if err != nil {
			return nil, fmt.Errorf("read frame certificate authority: %w", err)
		}
		roots = x509.NewCertPool()
		if !roots.AppendCertsFromPEM(pem) {
			return nil, errors.New("the frame certificate authority is invalid")
		}
	}
	transport := &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		TLSClientConfig:     &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
		ForceAttemptHTTP2:   true,
		MaxIdleConnsPerHost: 2,
		IdleConnTimeout:     30 * time.Second,
	}
	if fc.transports == nil {
		fc.transports = make(map[string]*http.Transport)
	}
	fc.transports[caFile] = transport
	return transport, nil
}

// request tries the frame's main manager URL, then its fallback URL when the first cannot be reached.
func (fc *frameClient) request(ctx context.Context, frame Frame, method, endpoint string, query url.Values, body []byte, timeout time.Duration) (*http.Response, error) {
	token, err := os.ReadFile(frame.APITokenFile)
	if err != nil {
		return nil, fmt.Errorf("read frame password: %w", err)
	}
	transport, err := fc.transport(frame.APICAFile)
	if err != nil {
		return nil, err
	}
	client := &http.Client{
		Transport: transport, Timeout: timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	var failures []string
	for _, address := range []string{frame.APIURL, frame.APIFallbackURL} {
		if address == "" {
			continue
		}
		base, err := url.Parse(address)
		if err != nil {
			return nil, err
		}
		target := base.JoinPath("api/v1", endpoint)
		target.RawQuery = query.Encode()
		var reader io.Reader
		if body != nil {
			reader = bytes.NewReader(body)
		}
		request, err := http.NewRequestWithContext(ctx, method, target.String(), reader)
		if err != nil {
			return nil, err
		}
		request.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
		if body != nil {
			request.Header.Set("Content-Type", "application/octet-stream")
		}
		response, err := client.Do(request)
		if err == nil && response.StatusCode != http.StatusMisdirectedRequest && response.StatusCode < 500 {
			return response, nil
		}
		if err == nil {
			err = fmt.Errorf("returned %s", response.Status)
			response.Body.Close()
		}
		failures = append(failures, fmt.Sprintf("%s: %v", address, err))
		if ctx.Err() != nil {
			break
		}
	}
	return nil, errors.New(strings.Join(failures, "; "))
}

// upload sends one photo. A photo that already exists under the same name counts as sent,
// because album names include a digest of the photo.
func (fc *frameClient) upload(ctx context.Context, frame Frame, name, uploader string, data []byte) error {
	query := url.Values{"path": {name}}
	if uploader != "" {
		query.Set("uploader", uploader)
	}
	response, err := fc.request(ctx, frame, http.MethodPut, "photos/file", query, data, 3*time.Minute)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusCreated, http.StatusConflict:
		return nil
	}
	message, _ := io.ReadAll(io.LimitReader(response.Body, 1024))
	err = fmt.Errorf("frame returned %s: %s", response.Status, strings.TrimSpace(string(message)))
	if response.StatusCode == http.StatusBadRequest || response.StatusCode == http.StatusRequestEntityTooLarge {
		return permanentError{err}
	}
	return err
}

// status checks that a frame's manager answers and accepts the configured password.
func (fc *frameClient) status(ctx context.Context, frame Frame) error {
	response, err := fc.request(ctx, frame, http.MethodGet, "status", nil, nil, 15*time.Second)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("frame returned %s", response.Status)
	}
	var document struct {
		APIVersion int `json:"apiVersion"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 64<<10)).Decode(&document); err != nil {
		return fmt.Errorf("read frame status: %w", err)
	}
	if document.APIVersion != 1 {
		return fmt.Errorf("unsupported frame API version %d", document.APIVersion)
	}
	return nil
}
