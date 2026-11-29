package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ttsRequest is the Fish Audio /v1/tts request body. The model is sent as
// a header, not in the body. normalize is false on purpose: the text is
// phonetic and must be spoken exactly as written.
type ttsRequest struct {
	Text        string `json:"text"`
	ReferenceID string `json:"reference_id"`
	Language    string `json:"language,omitempty"`
	Format      string `json:"format"`
	Normalize   bool   `json:"normalize"`
}

type ttsOptions struct {
	Text        string
	ReferenceID string
	Model       string
	Language    string
	Format      string
}

type fishClient struct {
	key        string
	base       string
	httpClient *http.Client
}

func newFishClient(key string) *fishClient {
	return &fishClient{
		key:  key,
		base: apiBase(),
		httpClient: &http.Client{
			Timeout: 120 * time.Second,
		},
	}
}

// synthesize writes the spoken audio for opts to outPath. It writes to a
// temporary file first and renames it only on success, so a failed
// request never leaves a partial mp3 behind. On 429 or 5xx it retries
// once after 10 seconds; on 401/403 it fails immediately, the key was
// rejected. The key is never included in any error.
func (c *fishClient) synthesize(ctx context.Context, opts ttsOptions, outPath string) (int64, error) {
	if strings.TrimSpace(opts.Text) == "" {
		return 0, fmt.Errorf("empty text")
	}
	if opts.ReferenceID == "" {
		opts.ReferenceID = defaultReferenceID
	}
	if opts.ReferenceID == "" {
		return 0, fmt.Errorf("missing reference_id: set it per scene, in the storyboard, with --reference-id, or at build time")
	}
	if opts.Model == "" {
		opts.Model = defaultModel
	}
	if opts.Format == "" {
		opts.Format = "mp3"
	}

	body, err := json.Marshal(ttsRequest{
		Text:        opts.Text,
		ReferenceID: opts.ReferenceID,
		Language:    opts.Language,
		Format:      opts.Format,
		Normalize:   false,
	})
	if err != nil {
		return 0, err
	}

	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return 0, ctx.Err()
			case <-time.After(10 * time.Second):
			}
		}
		n, err := synthesizeOnce(ctx, c, opts, body, outPath)
		if err == nil {
			return n, nil
		}
		lastErr = err
		if !isRetryable(err) {
			return 0, err
		}
	}
	return 0, lastErr
}

type httpError struct {
	status int
	body   string
}

func (e *httpError) Error() string {
	if e.status == http.StatusUnauthorized || e.status == http.StatusForbidden {
		return fmt.Sprintf("Fish Audio rejected the request (HTTP %d): check the API key", e.status)
	}
	if e.body != "" {
		return fmt.Sprintf("Fish Audio request failed (HTTP %d): %s", e.status, e.body)
	}
	return fmt.Sprintf("Fish Audio request failed (HTTP %d)", e.status)
}

func isRetryable(err error) bool {
	var herr *httpError
	if errors.As(err, &herr) {
		return herr.status == http.StatusTooManyRequests || herr.status >= 500
	}
	return false
}

func synthesizeOnce(ctx context.Context, c *fishClient, opts ttsOptions, body []byte, outPath string) (int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/v1/tts", bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("model", opts.Model)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		limited, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return 0, &httpError{status: resp.StatusCode, body: strings.TrimSpace(string(limited))}
	}

	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return 0, err
	}
	tmpPath := outPath + ".tmp"
	dst, err := os.Create(tmpPath)
	if err != nil {
		return 0, err
	}
	n, copyErr := io.Copy(dst, resp.Body)
	closeErr := dst.Close()
	if copyErr != nil {
		_ = os.Remove(tmpPath)
		return 0, copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tmpPath)
		return 0, closeErr
	}
	if n == 0 {
		_ = os.Remove(tmpPath)
		return 0, fmt.Errorf("Fish Audio returned empty audio")
	}
	if err := os.Rename(tmpPath, outPath); err != nil {
		_ = os.Remove(tmpPath)
		return 0, err
	}
	return n, nil
}
