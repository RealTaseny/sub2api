package service

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/httpclient"
	"github.com/klauspost/compress/zstd"
	"golang.org/x/sync/singleflight"
)

const (
	fingerprintManifest        = "manifest.json"
	fingerprintIndex           = "bank_index.json"
	fingerprintDetector        = "shared_detector.bin.gz"
	fingerprintCompressedLimit = 64 << 20
	fingerprintDecodedLimit    = 128 << 20
)

type FingerprintAssetService struct {
	cfg      config.OpenAIFingerprintConfig
	requests singleflight.Group
	publish  sync.Mutex
	current  atomic.Pointer[fingerprintBundle]
}

func NewFingerprintAssetService(cfg *config.Config) *FingerprintAssetService {
	return &FingerprintAssetService{cfg: cfg.OpenAI.Fingerprint}
}

type fingerprintLocalManifest struct {
	SourceHash string            `json:"source_sha256"`
	Files      map[string]string `json:"sha256"`
}

type fingerprintBundle map[string][]byte

func fingerprintDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (s *FingerprintAssetService) Asset(ctx context.Context, name string, refresh bool) ([]byte, error) {
	switch name {
	case fingerprintManifest, fingerprintIndex, fingerprintDetector:
	default:
		return nil, os.ErrNotExist
	}
	if current := s.current.Load(); current != nil && !refresh {
		return (*current)[name], nil
	}
	// A disconnected browser must not cancel another administrator's download.
	key := "assets"
	if refresh {
		key = "refresh"
	}
	result := s.requests.DoChan(key, func() (any, error) {
		s.publish.Lock()
		defer s.publish.Unlock()
		if !refresh {
			if current := s.current.Load(); current != nil {
				return *current, nil
			}
		}
		var bundle fingerprintBundle
		var err error
		if !refresh || s.cfg.SourceBaseURL == "" {
			bundle, err = s.readLocal()
			if err != nil && (s.cfg.SourceBaseURL == "" || !errors.Is(err, os.ErrNotExist)) {
				return nil, err
			}
		}
		if bundle == nil {
			downloadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
			defer cancel()
			bundle, err = s.download(downloadCtx)
			if err != nil {
				return nil, err
			}
		}
		s.current.Store(&bundle)
		return bundle, nil
	})
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case res := <-result:
		if res.Err != nil {
			return nil, res.Err
		}
		bundle, ok := res.Val.(fingerprintBundle)
		if !ok || len(bundle[name]) == 0 {
			return nil, errors.New("fingerprint data missing")
		}
		return bundle[name], nil
	}
}

func readFingerprintFile(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || int64(len(data)) > limit {
		return nil, errors.New("invalid cached fingerprint asset size")
	}
	return data, nil
}

func (s *FingerprintAssetService) readLocal() (fingerprintBundle, error) {
	raw, err := readFingerprintFile(filepath.Join(s.cfg.DataDir, fingerprintManifest), 1<<20)
	if err != nil {
		return nil, err
	}
	var manifest fingerprintLocalManifest
	if err = json.Unmarshal(raw, &manifest); err != nil {
		return nil, err
	}
	if hash := s.cfg.PinnedManifestHash; hash != "" && !strings.EqualFold(hash, manifest.SourceHash) {
		return nil, errors.New("cached manifest does not match pinned digest")
	}
	bundle := fingerprintBundle{fingerprintManifest: raw}
	for _, name := range []string{fingerprintIndex, fingerprintDetector} {
		data, err := readFingerprintFile(filepath.Join(s.cfg.DataDir, name), fingerprintDecodedLimit+1<<20)
		if err != nil {
			return nil, err
		}
		if fingerprintDigest(data) != manifest.Files[name] {
			return nil, fmt.Errorf("fingerprint checksum mismatch for %s", name)
		}
		bundle[name] = data
	}
	return bundle, nil
}

type fingerprintFile struct {
	Parts []string `json:"parts"`
	Bytes int64    `json:"bytes"`
}

var fingerprintPartPattern = regexp.MustCompile(`^(bank_index\.json|shared_detector\.bin)(?:\.([a-f0-9]{16}))?(?:\.[0-9]+)?\.zst$`)

func (s *FingerprintAssetService) download(ctx context.Context) (fingerprintBundle, error) {
	client, err := httpclient.GetClient(httpclient.Options{ProxyURL: s.cfg.ProxyURL, Timeout: 60 * time.Second})
	if err != nil {
		return nil, err
	}
	fetch := func(name string, limit int64) ([]byte, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(s.cfg.SourceBaseURL, "/")+"/data/"+name, nil)
		if err != nil {
			return nil, err
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("download %s: HTTP %d", name, resp.StatusCode)
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
		if err != nil {
			return nil, err
		}
		if int64(len(data)) > limit {
			return nil, fmt.Errorf("%s exceeds expected length", name)
		}
		return data, nil
	}
	raw, err := fetch(fingerprintManifest, 1<<20)
	if err != nil {
		return nil, err
	}
	manifest := fingerprintLocalManifest{SourceHash: fingerprintDigest(raw), Files: map[string]string{}}
	if hash := s.cfg.PinnedManifestHash; hash != "" && !strings.EqualFold(hash, manifest.SourceHash) {
		return nil, errors.New("fingerprint manifest digest mismatch")
	}
	var source map[string]fingerprintFile
	if err := json.Unmarshal(raw, &source); err != nil {
		return nil, err
	}
	bundle := fingerprintBundle{}
	for _, name := range []string{fingerprintIndex, "shared_detector.bin"} {
		info := source[name]
		if info.Bytes <= 0 || info.Bytes > fingerprintCompressedLimit || len(info.Parts) == 0 || len(info.Parts) > 128 {
			return nil, fmt.Errorf("invalid asset entry %s", name)
		}
		var compressed bytes.Buffer
		var digest string
		for i, part := range info.Parts {
			matches := fingerprintPartPattern.FindStringSubmatch(part)
			if matches == nil || matches[1] != name || (i > 0 && matches[2] != digest) {
				return nil, errors.New("invalid fingerprint part name")
			}
			digest = matches[2]
			data, err := fetch("chunks/"+part, info.Bytes-int64(compressed.Len()))
			if err != nil {
				return nil, err
			}
			_, _ = compressed.Write(data)
		}
		if int64(compressed.Len()) != info.Bytes || (digest != "" && !strings.HasPrefix(fingerprintDigest(compressed.Bytes()), digest)) {
			return nil, fmt.Errorf("invalid compressed %s", name)
		}
		decoder, err := zstd.NewReader(&compressed, zstd.WithDecoderMaxMemory(fingerprintDecodedLimit), zstd.WithDecoderConcurrency(1))
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(decoder, fingerprintDecodedLimit+1))
		decoder.Close()
		if err != nil || len(data) == 0 || len(data) > fingerprintDecodedLimit {
			return nil, fmt.Errorf("invalid zstd asset %s", name)
		}
		if name == fingerprintIndex {
			if !json.Valid(data) {
				return nil, errors.New("invalid fingerprint index")
			}
		} else {
			if len(data) < 4 || int64(binary.LittleEndian.Uint32(data)) > int64(len(data)-4) {
				return nil, errors.New("invalid detector header")
			}
			var header struct {
				Schema        string `json:"schema"`
				RerankVersion int    `json:"rerank_version"`
			}
			if json.Unmarshal(data[4:4+binary.LittleEndian.Uint32(data)], &header) != nil || header.Schema != "shared-detector-v2" || header.RerankVersion != 2 {
				return nil, errors.New("unsupported Dubias detector version")
			}
			var buf bytes.Buffer
			writer := gzip.NewWriter(&buf)
			if _, err = writer.Write(data); err != nil {
				return nil, err
			}
			if err = writer.Close(); err != nil {
				return nil, err
			}
			data = buf.Bytes()
			name = fingerprintDetector
		}
		manifest.Files[name] = fingerprintDigest(data)
		bundle[name] = data
	}
	bundle[fingerprintManifest], err = json.Marshal(manifest)
	if err != nil {
		return nil, err
	}
	if err := s.persist(bundle); err != nil {
		return nil, err
	}
	return bundle, nil
}

// Stage on the destination filesystem. Publish the manifest last so a reader
// never accepts a mixture of generations, even after an interrupted refresh.
func (s *FingerprintAssetService) persist(bundle fingerprintBundle) error {
	if err := os.MkdirAll(s.cfg.DataDir, 0750); err != nil {
		return err
	}
	staging, err := os.MkdirTemp(s.cfg.DataDir, ".refresh-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(staging) }()
	names := []string{fingerprintIndex, fingerprintDetector, fingerprintManifest}
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(staging, name), bundle[name], 0600); err != nil {
			return err
		}
	}
	for _, name := range names {
		if err := os.Rename(filepath.Join(staging, name), filepath.Join(s.cfg.DataDir, name)); err != nil {
			return err
		}
	}
	return nil
}
