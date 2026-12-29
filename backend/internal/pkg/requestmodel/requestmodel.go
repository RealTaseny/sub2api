// Package requestmodel inspects JSON for gateway allowlists and conflicting fields.
package requestmodel

import (
	"net/http"
	"strconv"
	"strings"
	"unsafe"

	"github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/tidwall/gjson"
)

// FromBodyCandidates returns every top-level model string in wire order, so
// duplicate keys cannot make admission and forwarding see different models.
func FromBodyCandidates(body []byte) []string {
	doc := TrimUTF8BOM(body)
	if !LooksLikeJSON(doc) {
		return nil
	}
	// Borrow bytes only during this scan. Each retained model owns a copy.
	root := gjson.Parse(unsafe.String(unsafe.SliceData(doc), len(doc)))
	var out []string
	root.ForEach(func(key, value gjson.Result) bool {
		if value.Type == gjson.String && strings.EqualFold(key.String(), "model") {
			if trimmed := strings.TrimSpace(value.String()); trimmed != "" {
				out = append(out, strings.Clone(trimmed))
			}
		}
		return true
	})
	return out
}

// ResetRequestBody 把已读取（可能已被改写）的请求体回填到请求上，
// 供后续 handler 重新读取。使用 httputil.PrereadBody 回填，后续经
// ReadRequestBodyWithPrealloc 读取时零拷贝。
func ResetRequestBody(req *http.Request, body []byte) {
	if req == nil {
		return
	}
	req.Body = httputil.NewPrereadBody(body)
	req.ContentLength = int64(len(body))
	req.Header.Set("Content-Length", strconv.Itoa(len(body)))
}
