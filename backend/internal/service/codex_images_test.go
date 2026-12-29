package service

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/stretchr/testify/require"
)

func TestCodexImageFallbackBoundaries(t *testing.T) {
	for _, tc := range []struct {
		model  string
		status int
		detail string
		paths  []string
	}{
		{"gpt-image-2", 404, "", []string{codexEdits, codexGenerations, codexEndpoint}},
		{"gpt-image-2.6-flare", 405, "", []string{codexEdits, codexGenerations}},
		{"gpt-image-2", 404, `{"error":{"code":"model_not_found"}}`, []string{codexEdits}},
		{"gpt-image-2", 429, "", []string{codexEdits}},
		{"gpt-image-2", 503, "", []string{codexEdits}},
	} {
		f := newSIWCTest(t)
		f.repo.account.Credentials["codex_state"] = "ready"
		f.repo.account.Credentials["codex_oauth"] = map[string]any{"subject": "user", "workspace": "one", "expires_at": time.Now().Add(time.Hour).Unix(), "access_token": "secondary", "refresh_token": "rt"}
		raw, err := NormalizeCodexImages([]byte(`{"prompt":"test","image":"https://example.org/input.png","model":"`+tc.model+`"}`), "application/json", true)
		require.NoError(t, err)
		req, err := openai.NormalizeSIWCResponses(raw, false)
		require.NoError(t, err)
		in := &SIWCInference{SIWCRequest: req, CodexImage: true, ImageEvent: "image_edit"}
		require.NoError(t, codexImageBody(in.Body, true))
		paths := []string{}
		svc := &OpenAIGatewayService{codexRefresh: f.refresh, httpUpstream: siwcGatewayTransport(func(r *http.Request, _ string) (*http.Response, error) {
			require.Equal(t, "chatgpt.com", r.URL.Host)
			require.Equal(t, "Bearer secondary", r.Header.Get("Authorization"))
			require.True(t, HTTPUpstreamRedirectsDisabled(r.Context()))
			paths = append(paths, r.URL.Path)
			require.LessOrEqual(t, len(paths), len(tc.paths))
			return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.detail))}, nil
		})}
		_, _, failure := svc.sendCodexImage(t.Context(), f.account(), in, in.Body, tc.model)
		require.NotNil(t, failure)
		require.Equal(t, tc.paths, paths)
	}
}

func TestCodexImageMultipartEdit(t *testing.T) {
	var data bytes.Buffer
	writer := multipart.NewWriter(&data)
	require.NoError(t, writer.WriteField("prompt", "edit"))
	part, err := writer.CreateFormFile("image[]", "example.png")
	require.NoError(t, err)
	_, err = part.Write([]byte("\x89PNG\r\n\x1a\n"))
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	raw, err := NormalizeCodexImages(data.Bytes(), writer.FormDataContentType(), true)
	require.NoError(t, err)
	require.True(t, json.Valid(raw))
	require.Contains(t, string(raw), `"action":"edit"`)
	require.Contains(t, string(raw), "data:image/png;base64,")
	for _, invalid := range []string{`{}`, `{"prompt":"x","n":2}`, `{"prompt":"x","image":"file:///tmp/img"}`} {
		_, err = NormalizeCodexImages([]byte(invalid), "application/json", true)
		require.Error(t, err)
	}
}
