package service

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/klauspost/compress/zstd"
	"github.com/stretchr/testify/require"
)

func TestFingerprintAssetsValidatePublishAndReadOffline(t *testing.T) {
	index := []byte(`{"built_at":"fixture","models":[]}`)
	header := []byte(`{"schema":"shared-detector-v2","rerank_version":2}`)
	detector := append(binary.LittleEndian.AppendUint32(nil, uint32(len(header))), header...)
	detector = append(detector, make([]byte, 16)...)
	compressor, err := zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1))
	require.NoError(t, err)
	defer func() { _ = compressor.Close() }()
	manifest := map[string]fingerprintFile{}
	chunks := map[string][]byte{}
	for name, data := range map[string][]byte{fingerprintIndex: index, "shared_detector.bin": detector} {
		raw := compressor.EncodeAll(data, nil)
		prefix := name + "." + fingerprintDigest(raw)[:16]
		parts := []string{prefix + ".0.zst", prefix + ".1.zst"}
		manifest[name] = fingerprintFile{Parts: parts, Bytes: int64(len(raw))}
		chunks[parts[0]] = raw[:len(raw)/2]
		chunks[parts[1]] = raw[len(raw)/2:]
	}
	source, err := json.Marshal(manifest)
	require.NoError(t, err)
	var requests atomic.Int32
	var corrupt atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path == "/data/manifest.json" {
			_, _ = w.Write(source)
			return
		}
		data, ok := chunks[strings.TrimPrefix(r.URL.Path, "/data/chunks/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if corrupt.Load() {
			data = bytes.Repeat([]byte{1}, len(data))
		}
		_, _ = w.Write(data)
	}))
	defer server.Close()
	cfg := &config.Config{}
	cfg.OpenAI.Fingerprint = config.OpenAIFingerprintConfig{SourceBaseURL: server.URL, DataDir: t.TempDir(), PinnedManifestHash: fingerprintDigest(source)}
	ctx := context.Background()
	svc := NewFingerprintAssetService(cfg)
	for _, name := range []string{"../../../server", "shared_detector.bin", "bank_index.json.zst", "unified_reference.jsonl", ""} {
		_, err := svc.Asset(ctx, name, false)
		require.ErrorIs(t, err, os.ErrNotExist)
	}
	require.Zero(t, requests.Load())
	var group sync.WaitGroup
	for i := range 12 {
		group.Go(func() {
			name := []string{fingerprintManifest, fingerprintIndex, fingerprintDetector}[i%3]
			data, err := svc.Asset(ctx, name, false)
			if err != nil || len(data) == 0 {
				t.Errorf("read %s: %v", name, err)
			}
		})
	}
	group.Wait()
	require.EqualValues(t, 5, requests.Load())
	indexResult, err := svc.Asset(ctx, fingerprintIndex, false)
	require.NoError(t, err)
	require.Equal(t, index, indexResult)
	data, err := svc.Asset(ctx, fingerprintDetector, false)
	require.NoError(t, err)
	gz, err := gzip.NewReader(bytes.NewReader(data))
	require.NoError(t, err)
	decoded, err := io.ReadAll(gz)
	require.NoError(t, err)
	require.NoError(t, gz.Close())
	require.Equal(t, detector, decoded)
	raw, err := svc.Asset(ctx, fingerprintManifest, false)
	require.NoError(t, err)
	var local fingerprintLocalManifest
	require.NoError(t, json.Unmarshal(raw, &local))
	require.Equal(t, fingerprintDigest(source), local.SourceHash)
	require.Equal(t, fingerprintDigest(index), local.Files[fingerprintIndex])
	require.Equal(t, fingerprintDigest(data), local.Files[fingerprintDetector])

	// A broken update must not replace the previously verified generation.
	corrupt.Store(true)
	_, err = svc.Asset(ctx, fingerprintManifest, true)
	require.ErrorContains(t, err, "invalid compressed")
	cfg.OpenAI.Fingerprint.SourceBaseURL = ""
	offline := NewFingerprintAssetService(cfg)
	cached, err := offline.Asset(ctx, fingerprintManifest, false)
	require.NoError(t, err)
	require.Equal(t, raw, cached)
	cfg.OpenAI.Fingerprint.PinnedManifestHash = strings.Repeat("0", 64)
	_, err = NewFingerprintAssetService(cfg).Asset(ctx, fingerprintManifest, false)
	require.ErrorContains(t, err, "pinned digest")
	cfg.OpenAI.Fingerprint.SourceBaseURL = server.URL
	_, err = NewFingerprintAssetService(cfg).Asset(ctx, fingerprintManifest, true)
	require.ErrorContains(t, err, "manifest digest mismatch")
	require.NoError(t, os.WriteFile(filepath.Join(cfg.OpenAI.Fingerprint.DataDir, fingerprintIndex), []byte("dirty"), 0600))
	_, err = offline.Asset(ctx, fingerprintIndex, true)
	require.ErrorContains(t, err, "checksum mismatch")
}

func TestFingerprintAssetsDenyMalformedManifestBeforeFetch(t *testing.T) {
	for _, part := range []string{"../host.zst", "https://bad.example/data", "shared_detector.bin.0.zst", "bank_index.json.9.json", "%2fdata.zst"} {
		t.Run(part, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				_ = json.NewEncoder(w).Encode(map[string]fingerprintFile{fingerprintIndex: {Bytes: 123, Parts: []string{part}}})
			}))
			defer server.Close()
			cfg := &config.Config{}
			cfg.OpenAI.Fingerprint = config.OpenAIFingerprintConfig{SourceBaseURL: server.URL, DataDir: t.TempDir()}
			_, err := NewFingerprintAssetService(cfg).Asset(t.Context(), fingerprintManifest, false)
			require.ErrorContains(t, err, "invalid fingerprint part")
			require.EqualValues(t, 1, calls.Load())
		})
	}
}
