package requestmodel

import (
	"bytes"
	"hash/maphash"
	"strconv"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// utf8BOM 是部分客户端写在 JSON 文档前的 UTF-8 字节序标记。网关 handler 的宽容
// 读取（httputil.ReadLenientJSONRequestBodyWithPrealloc）会先剥掉它再解析，
// 准入与歧义检查必须看同一份字节。
var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// TrimUTF8BOM 去掉请求体开头的 UTF-8 BOM（与宽容读取的规则一致），否则原样返回。
func TrimUTF8BOM(body []byte) []byte {
	return bytes.TrimPrefix(body, utf8BOM)
}

// LooksLikeJSON 判断（已去 BOM 的）请求体首个非空白字节是否为 JSON 对象或数组。
//
// 是否按 JSON 检查只看内容、不看 Content-Type：JSON handler 从不校验请求头，
// 客户端错误声明内容类型不会影响 JSON 解析。
func LooksLikeJSON(body []byte) bool {
	for _, c := range body {
		// 与 gjson 一致：首个值之前所有 <= 0x20 的字节都当空白跳过。
		if c <= ' ' {
			continue
		}
		return c == '{' || c == '['
	}
	return false
}

// ConflictingField detects duplicate JSON keys before billing or forwarding.
// Protocol keys are case folded. Schema properties and user-defined objects
// retain exact case. A single scan checks nested objects and array members.
func ConflictingField(body []byte) (string, bool) {
	doc := TrimUTF8BOM(body)
	if !LooksLikeJSON(doc) {
		return "", false
	}
	return scanDuplicateMember(doc)
}

// maxConflictDepth 与 encoding/json 的嵌套上限一致。
const maxConflictDepth = 10000

// conflictLinearScanLimit 以内的对象线性比较哈希，超过后改用 map。
const conflictLinearScanLimit = 32

// conflictHashSeed 每个进程随机生成：客户端无法构造哈希碰撞。碰撞只会让请求被
// 误拒（fail closed），不会放过重复键。
var conflictHashSeed = maphash.MakeSeed()

type scanFrame struct {
	object  bool
	fold    bool // 是否按大小写折叠比较本对象的成员名
	wantKey bool // object：下一个字符串是成员名
	// 当前成员名在请求体中的原始范围（不含引号），用于路径与自由键判定。
	keyStart, keyEnd int
	keyEscaped       bool
	index            int // array：当前元素下标
	hashStart        int // object：本对象成员哈希在 scanner.hashes 中的起点
	seen             map[uint64]struct{}
}

type duplicateScanner struct {
	body   []byte
	stack  []scanFrame
	hashes []uint64
	hash   maphash.Hash
	runes  []byte
	names  []byte
}

func scanDuplicateMember(body []byte) (string, bool) {
	s := duplicateScanner{body: body}
	s.hash.SetSeed(conflictHashSeed)
	overflow := 0 // 超过 maxConflictDepth 后未闭合的括号数
	for i := 0; i < len(body); {
		switch c := body[i]; c {
		case '{', '[':
			if overflow > 0 || len(s.stack) >= maxConflictDepth {
				overflow++
			} else {
				s.push(c == '{')
			}
			i++
		case '}', ']':
			if overflow > 0 {
				overflow--
			} else if n := len(s.stack); n > 0 {
				if top := s.stack[n-1]; top.object {
					s.hashes = s.hashes[:top.hashStart]
				}
				s.stack = s.stack[:n-1]
				if n == 1 {
					return "", false
				}
			}
			i++
		case ',':
			if n := len(s.stack); overflow == 0 && n > 0 {
				if top := &s.stack[n-1]; top.object {
					top.wantKey = true
				} else {
					top.index++
				}
			}
			i++
		case '"':
			end, escaped := scanJSONString(body, i+1)
			if n := len(s.stack); overflow == 0 && n > 0 && s.stack[n-1].object && s.stack[n-1].wantKey {
				top := &s.stack[n-1]
				top.wantKey = false
				top.keyStart, top.keyEnd, top.keyEscaped = i+1, end, escaped
				if s.repeated(top) {
					return s.path(), true
				}
			}
			i = end + 1
		default:
			i++
		}
	}
	return "", false
}

func (s *duplicateScanner) push(object bool) {
	fold := true

	if n := len(s.stack); n > 0 {
		parent := &s.stack[n-1]
		fold = parent.fold
		if fold && parent.object {
			s.names = appendMemberName(s.names[:0], s.body[parent.keyStart:parent.keyEnd], parent.keyEscaped, false)
			fold = !isFreeformMember(s.names, n > 1)

		}
	}
	s.stack = append(s.stack, scanFrame{object: object, fold: fold, wantKey: object, hashStart: len(s.hashes)})
}

// repeated 登记 top 的当前成员名，返回它是否与本对象中更早的成员重名。
func (s *duplicateScanner) repeated(top *scanFrame) bool {
	s.hash.Reset()
	s.runes = appendMemberName(s.runes[:0], s.body[top.keyStart:top.keyEnd], top.keyEscaped, top.fold)
	_, _ = s.hash.Write(s.runes)
	sum := s.hash.Sum64()

	if top.seen != nil {
		if _, dup := top.seen[sum]; dup {
			return true
		}
		top.seen[sum] = struct{}{}
		return false
	}
	for _, seen := range s.hashes[top.hashStart:] {
		if seen == sum {
			return true
		}
	}
	s.hashes = append(s.hashes, sum)
	if len(s.hashes)-top.hashStart > conflictLinearScanLimit {
		// 子对象的哈希总在其闭合时截掉，本对象的哈希在切片末尾连续。
		top.seen = make(map[uint64]struct{}, 4*conflictLinearScanLimit)
		for _, seen := range s.hashes[top.hashStart:] {
			top.seen[seen] = struct{}{}
		}
		s.hashes = s.hashes[:top.hashStart]
	}
	return false
}

// path 把当前栈拼成 a.b[0].c；结果是新分配的字符串，不引用请求体。
func (s *duplicateScanner) path() string {
	var out []byte
	for _, frame := range s.stack {
		if !frame.object {
			out = append(out, '[')
			out = strconv.AppendInt(out, int64(frame.index), 10)
			out = append(out, ']')
			continue
		}
		if len(out) > 0 {
			out = append(out, '.')
		}
		out = appendMemberName(out, s.body[frame.keyStart:frame.keyEnd], frame.keyEscaped, false)
	}
	return string(out)
}

// User-defined keys can differ in case, e.g. schema properties id and ID.
var freeformMembers = []string{
	"properties", "patternProperties", "$defs", "definitions", "dependentSchemas",
	"dependentRequired", "dependencies", "default", "const", "examples", "enum",
	"arguments", "variables", "headers", "labels", "metadata",
}

func isFreeformMember(name []byte, nested bool) bool {
	for _, candidate := range freeformMembers {
		if bytes.EqualFold(name, []byte(candidate)) {
			return true
		}
	}
	return nested && (bytes.EqualFold(name, []byte("input")) || bytes.EqualFold(name, []byte("response")))
}

// scanJSONString 从字符串内容起点 i 找到闭合引号的下标（找不到返回 len(b)），
// 并报告内容中是否含转义。每个字节最多访问常数次：先找下一个引号，再看它前面
// 连续反斜杠的个数，奇数说明引号被转义，从引号之后继续找。
func scanJSONString(b []byte, i int) (int, bool) {
	escaped := false
	for i < len(b) {
		quote := bytes.IndexByte(b[i:], '"')
		if quote < 0 {
			return len(b), escaped || bytes.IndexByte(b[i:], '\\') >= 0
		}
		end := i + quote
		if !escaped && bytes.IndexByte(b[i:end], '\\') >= 0 {
			escaped = true
		}
		backslashes := 0
		for j := end - 1; j >= i && b[j] == '\\'; j-- {
			backslashes++
		}
		if backslashes%2 == 0 {
			return end, escaped
		}
		i = end + 1
	}
	return len(b), escaped
}

// appendMemberName 把原始成员名按 encoding/json 的规则解码（转义、无效 UTF-8 与
// 孤立代理项替换为 U+FFFD）后追加到 dst；fold 时逐字符做大小写折叠。
func appendMemberName(dst, raw []byte, escaped, fold bool) []byte {
	for i := 0; i < len(raw); {
		var r rune
		if raw[i] == '\\' && escaped && i+1 < len(raw) {
			r, i = decodeJSONEscape(raw, i)
		} else if raw[i] < utf8.RuneSelf {
			r = rune(raw[i])
			i++
		} else {
			var size int
			r, size = utf8.DecodeRune(raw[i:])
			i += size
		}
		if fold {
			r = foldRune(r)
		}
		dst = utf8.AppendRune(dst, r)
	}
	return dst
}

// decodeJSONEscape 解码 raw[i] 处的转义序列，返回字符与下一个下标。
func decodeJSONEscape(raw []byte, i int) (rune, int) {
	switch raw[i+1] {
	case 'b':
		return '\b', i + 2
	case 'f':
		return '\f', i + 2
	case 'n':
		return '\n', i + 2
	case 'r':
		return '\r', i + 2
	case 't':
		return '\t', i + 2
	case 'u':
		r, ok := hex4(raw, i+2)
		if !ok {
			return rune(raw[i+1]), i + 2
		}
		if utf16.IsSurrogate(r) {
			if i+11 < len(raw) && raw[i+6] == '\\' && raw[i+7] == 'u' {
				if r2, ok := hex4(raw, i+8); ok {
					if dec := utf16.DecodeRune(r, r2); dec != unicode.ReplacementChar {
						return dec, i + 12
					}
				}
			}
			return unicode.ReplacementChar, i + 6
		}
		return r, i + 6
	default:
		return rune(raw[i+1]), i + 2
	}
}

func hex4(raw []byte, i int) (rune, bool) {
	if i+4 > len(raw) {
		return 0, false
	}
	var r rune
	for _, c := range raw[i : i+4] {
		switch {
		case '0' <= c && c <= '9':
			c -= '0'
		case 'a' <= c && c <= 'f':
			c = c - 'a' + 10
		case 'A' <= c && c <= 'F':
			c = c - 'A' + 10
		default:
			return 0, false
		}
		r = r*16 + rune(c)
	}
	return r, true
}

// foldRune 返回 r 所在大小写折叠轨道上的固定代表，只有大小写不同的字符映射到
// 同一个值（与 encoding/json 结构体字段的大小写不敏感匹配一致，覆盖 ſ、开尔文
// 符号 K）。拉丁字母取小写。
func foldRune(r rune) rune {
	if r < utf8.RuneSelf {
		// ASCII 字母的轨道代表就是其小写（k、s 的非 ASCII 成员都更大）。
		if 'A' <= r && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}
	folded := r
	for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
		if next < folded {
			folded = next
		}
	}
	if folded >= 'A' && folded <= 'Z' {
		folded += 'a' - 'A'
	}
	return folded
}
