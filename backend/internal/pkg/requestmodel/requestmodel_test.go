package requestmodel

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
)

func TestFromBodyCandidatesRetainsOnlyModelValues(t *testing.T) {
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	models := func() []string {
		body := []byte(`{"model":"public-model","metadata":{"model":"nested-model"},"input":"` + strings.Repeat("x", 16<<20) + `"}`)
		return FromBodyCandidates(body)
	}()
	runtime.GC()
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	retained := int64(after.HeapAlloc) - int64(before.HeapAlloc)
	if len(models) != 1 || models[0] != "public-model" {
		t.Fatalf("model candidates = %q", models)
	}
	if retained > 2<<20 {
		t.Fatalf("model candidates retain %d bytes of the large request", retained)
	}
	runtime.KeepAlive(models)
}

func TestResetRequestBodyAllowsRereadWithoutCopy(t *testing.T) {
	body := []byte(`{"model":"gpt-5.4","input":"hi"}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(body))

	ResetRequestBody(req, body)

	got, err := httputil.ReadRequestBodyWithPrealloc(req)
	if err != nil {
		t.Fatalf("reread: %v", err)
	}
	if &got[0] != &body[0] {
		t.Fatalf("expected zero-copy reread of the same slice")
	}
	if req.ContentLength != int64(len(body)) {
		t.Fatalf("content length mismatch: %d", req.ContentLength)
	}
	if req.Header.Get("Content-Length") != strconv.Itoa(len(body)) {
		t.Fatalf("content-length header mismatch: %q", req.Header.Get("Content-Length"))
	}
}

func TestResetRequestBodyNilRequestIsNoop(t *testing.T) {
	ResetRequestBody(nil, []byte("x"))
}

func TestFromBodyCandidatesIncludesCaseVariantsAndDuplicates(t *testing.T) {
	// encoding/json 绑定对键名大小写不敏感、重复键取末值；gjson 取首个。
	// 候选集必须包含全部出现。
	got := FromBodyCandidates([]byte(`{"Model":"caps-model"}`))
	if len(got) != 1 || got[0] != "caps-model" {
		t.Fatalf("case-variant key must be a candidate, got %#v", got)
	}

	got = FromBodyCandidates([]byte(`{"model":"first","model":"last"}`))
	if len(got) != 2 || got[0] != "first" || got[1] != "last" {
		t.Fatalf("duplicate keys must both be candidates, got %#v", got)
	}
}

func TestFromBodyCandidatesRequiresTopLevelModel(t *testing.T) {
	for _, s := range []string{`{"input":[{"model":"nested"}]}`, `{"model":"  "}`, `{"metadata":{"model":"label"}}`, `model=unstructured`} {
		if got := FromBodyCandidates([]byte(s)); len(got) != 0 {
			t.Fatalf("unexpected model candidates %v", got)
		}
	}
	got := FromBodyCandidates([]byte("\xef\xbb\xbf" + `{"model":" gpt-5.4 "}`))
	if len(got) != 1 || got[0] != "gpt-5.4" {
		t.Fatalf("BOM-prefixed model candidates %v", got)
	}
}
