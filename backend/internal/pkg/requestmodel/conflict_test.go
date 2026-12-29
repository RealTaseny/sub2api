package requestmodel

import (
	"encoding/json"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestConflictingFieldJSONReportsDuplicates(t *testing.T) {
	tests := []struct {
		name string
		body string
		want string
	}{
		{name: "重复 model 取值不同", body: `{"model":"gpt-5.4-nano","max_tokens":64,"model":"gpt-5.4"}`, want: "model"},
		{name: "取值相同的重复 model", body: `{"model":"gpt-5.4","input":"hi","model":"gpt-5.4"}`, want: "model"},
		{name: "三个 model", body: `{"model":"a","model":"a","model":"b"}`, want: "model"},
		{name: "大小写变体", body: `{"model":"gpt-5.4-nano","MODEL":"gpt-5.4"}`, want: "MODEL"},
		{name: "取值相同的大小写变体", body: `{"model":"gpt-5.4","Model":"gpt-5.4"}`, want: "Model"},
		{name: "转义写法", body: `{"model":"cheap","\u006dodel":"expensive"}`, want: "model"},
		{name: "代理对转义", body: `{"\ud83d\ude00":1,"` + "\U0001F600" + `":2}`, want: "\U0001F600"},
		{name: "孤立代理项与无效 UTF-8 都解码为 U+FFFD", body: "{\"m\\ud800\":1,\"m\xff\":2}", want: "m\uFFFD"},
		{name: "长 s 折叠为 s", body: "{\"service_tier\":\"flex\",\"\u017Fervice_tier\":\"priority\"}", want: "\u017Fervice_tier"},
		{name: "开尔文符号折叠为 k", body: "{\"top_k\":1,\"top_\u212a\":2}", want: "top_\u212a"},
		{name: "service_tier 取值不同", body: `{"model":"gpt-5.4","service_tier":"default","input":"hi","service_tier":"priority"}`, want: "service_tier"},
		{name: "类型不同", body: `{"model":"cheap","model":null}`, want: "model"},
		{name: "内容字段", body: `{"messages":[],"model":"a","messages":[{"role":"user","content":"hi"}]}`, want: "messages"},
		{name: "前导空白", body: " \n" + `{"model":"a","model":"b"}`, want: "model"},
		{name: "UTF-8 BOM", body: "\xef\xbb\xbf" + `{"model":"a","model":"b"}`, want: "model"},
		{name: "嵌套 reasoning.effort 取值不同", body: `{"model":"gpt-5.4","reasoning":{"effort":"low","effort":"xhigh"},"input":"hi"}`, want: "reasoning.effort"},
		{name: "嵌套 reasoning.effort 取值相同", body: `{"model":"gpt-5.4","reasoning":{"effort":"xhigh","effort":"xhigh"},"input":"hi"}`, want: "reasoning.effort"},
		{name: "嵌套大小写变体", body: `{"model":"gpt-5.4","input":"hi","reasoning":{"effort":"low","Effort":"xhigh"}}`, want: "reasoning.Effort"},
		{name: "output_config 大小写变体", body: `{"model":"m","output_config":{"effort":"low","EFFORT":"max"}}`, want: "output_config.EFFORT"},
		{name: "嵌套 thinking.type", body: `{"model":"m","thinking":{"type":"disabled","budget_tokens":1024,"type":"enabled"}}`, want: "thinking.type"},
		{name: "嵌套对象里的重复键", body: `{"model":"a","metadata":{"user_id":"1","user_id":"2"}}`, want: "metadata.user_id"},
		{name: "metadata custom key duplicate", body: `{"metadata":{"batch":"one","batch":"two"}}`, want: "metadata.batch"},
		{name: "数组元素里的重复键", body: `{"messages":[{"role":"user","content":"a"},{"role":"user","role":"assistant"}]}`, want: "messages[1].role"},
		{name: "嵌套转义写法", body: `{"reasoning":{"effort":"low","\u0065ffort":"xhigh"}}`, want: "reasoning.effort"},
		{name: "深层嵌套", body: `{"a":[[{"b":{"c":1,"c":2}}]]}`, want: "a[0][0].b.c"},
		{name: "自由键空间内的精确重复", body: `{"tools":[{"parameters":{"properties":{"id":{},"id":{}}}}]}`, want: "tools[0].parameters.properties.id"},
		{name: "前导控制字节（gjson 当空白跳过）", body: "\x0b{\"model\":\"a\",\"model\":\"b\"}", want: "model"},
		{name: "顶层 input 仍做折叠", body: `{"input":[{"role":"user","Role":"system","content":"x"}]}`, want: "input[0].Role"},
		{name: "超深子树之后的同层重复", body: `{"model":"a","x":` + strings.Repeat("[", maxConflictDepth+5) + strings.Repeat("]", maxConflictDepth+5) + `,"model":"b"}`, want: "model"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, conflict := ConflictingField([]byte(tt.body))
			require.True(t, conflict)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestConflictingFieldJSONAcceptsUnambiguousBodies(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "空请求体", body: ""},
		{name: "空对象", body: `{}`},
		{name: "普通请求", body: `{"model":"a","max_tokens":1,"stream":true,"messages":[]}`},
		{name: "相近但不同的字段名", body: `{"model":"a","models":"b","model_id":"c"}`},
		{name: "兄弟对象里的同名键", body: `{"a":{"x":1},"b":{"x":2},"c":[{"x":1},{"x":2}]}`},
		{name: "父子对象同名键", body: `{"model":"m","metadata":{"model":"other"}}`},
		{name: "metadata custom key case", body: `{"model":"m","metadata":{"Batch":"one","batch":"two"}}`},
		{name: "schema 属性大小写不同", body: `{"tools":[{"parameters":{"type":"object","properties":{"id":{"type":"string"},"ID":{"type":"integer"}}}}]}`},
		{name: "tool_use 参数大小写不同", body: `{"messages":[{"role":"assistant","content":[{"type":"tool_use","id":"t","name":"f","input":{"path":"a","Path":"b"}}]}]}`},
		{name: "提示词模板变量大小写不同", body: `{"prompt":{"id":"p","variables":{"name":"a","Name":"b"}}}`},
		{name: "MCP 请求头大小写不同", body: `{"tools":[{"type":"mcp","headers":{"Authorization":"a","authorization":"b"}}]}`},
		{name: "dependentRequired 大小写不同", body: `{"s":{"dependentRequired":{"a":[],"A":[]}}}`},
		{name: "转义写法的自由键名", body: `{"tools":[{"parameters":{"prop\u0065rties":{"id":{},"ID":{}}}}]}`},
		{name: "只读首个顶层值", body: `{"model":"a"}{"model":"a","model":"b"}`},
		{name: "字符串值里出现字段名", body: `{"model":"a","input":"{\"model\":\"b\",\"model\":\"c\"}"}`},
		{name: "字符串里的括号与逗号", body: `{"a":"{[,\"]}","b":"\\","c":1}`},
		{name: "顶层数组里的不同对象", body: `[{"model":"a"},{"model":"b"}]`},
		{name: "不是 JSON", body: `model=a&model=b`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, conflict := ConflictingField([]byte(tt.body))
			require.False(t, conflict, got)
			require.Empty(t, got)
		})
	}
}

// 规则和它要防的解析器行为绑在一起：未报告冲突的请求体，gjson（首个、大小写
// 敏感）和 encoding/json 结构体绑定（末值、大小写不敏感）读到的值必须一致。
func TestConflictingFieldMatchesParserDisagreement(t *testing.T) {
	tests := []struct {
		body            string
		conflict        bool
		parsersDisagree bool
	}{
		{body: `{"model":"first","model":"last"}`, conflict: true, parsersDisagree: true},
		{body: `{"model":"first","MODEL":"last"}`, conflict: true, parsersDisagree: true},
		{body: `{"MODEL":"first","model":"last"}`, conflict: true},
		{body: `{"model":"same","Model":"same"}`, conflict: true},
		{body: `{"model":"only","reasoning":{"effort":"low","Effort":"xhigh"}}`, conflict: true},
		{body: `{"model":"only","reasoning":{"effort":"low"}}`},
	}
	for _, tt := range tests {
		t.Run(tt.body, func(t *testing.T) {
			var decoded struct {
				Model     string `json:"model"`
				Reasoning struct {
					Effort string `json:"effort"`
				} `json:"reasoning"`
			}
			require.NoError(t, json.Unmarshal([]byte(tt.body), &decoded))
			first := gjson.Get(tt.body, "model").String()
			require.Equal(t, tt.parsersDisagree, first != decoded.Model)

			_, conflict := ConflictingField([]byte(tt.body))
			require.Equal(t, tt.conflict, conflict)
			if !conflict {
				require.Equal(t, first, decoded.Model)
				require.Equal(t, gjson.Get(tt.body, "reasoning.effort").String(), decoded.Reasoning.Effort)
			}
		})
	}
}

func TestConflictingFieldReturnsIndependentCopy(t *testing.T) {
	body := []byte(`{"outer":{"model":"a","model":"b"}}`)
	got, conflict := ConflictingField(body)
	require.True(t, conflict)
	for i := range body {
		body[i] = 'x'
	}
	require.Equal(t, "outer.model", got)
}

func TestConflictingFieldManyMembersUsesIndex(t *testing.T) {
	var b strings.Builder
	_, _ = b.WriteString(`{"model":"m","tool":{`)
	for i := 0; i < 100; i++ {
		fmt.Fprintf(&b, `"k%d":%d,`, i, i)
	}
	body := b.String()

	got, conflict := ConflictingField([]byte(body + `"K3":3}}`))
	require.True(t, conflict, "duplicates past the linear-scan limit must be found")
	require.Equal(t, "tool.K3", got)

	_, conflict = ConflictingField([]byte(body + `"k100":0}}`))
	require.False(t, conflict)
}

// 回归：扫描是线性的，深嵌套不能放大 CPU（逐层递归时 1 MB、9990 层约 1.6 s）。
func TestConflictingFieldDeepNestingIsLinear(t *testing.T) {
	depth := maxConflictDepth - 10
	body := []byte(`{"input":` + strings.Repeat("[", depth) + `"` + strings.Repeat("a", 1<<20) + `"` + strings.Repeat("]", depth) + `}`)
	start := time.Now()
	_, conflict := ConflictingField(body)
	require.False(t, conflict)
	require.Less(t, time.Since(start), 200*time.Millisecond)

	objects := []byte(strings.Repeat(`{"a":`, maxConflictDepth+50) + "1" + strings.Repeat("}", maxConflictDepth+50))
	_, conflict = ConflictingField(objects)
	require.False(t, conflict)
}

// 回归：大对象的判重内存与请求体同一量级（逐键存字符串时峰值约为请求体的 16 倍）。
// 64 位哈希 map 含扩容过程的累计分配约 6～7 倍，峰值约 2～3 倍。
func TestConflictingFieldManyKeysMemoryIsBounded(t *testing.T) {
	var b strings.Builder
	_, _ = b.WriteString(`{"x":{`)
	const keys = 1 << 20
	for i := 0; i < keys; i++ {
		if i > 0 {
			_ = b.WriteByte(',')
		}
		fmt.Fprintf(&b, `"%d":1`, i)
	}
	_, _ = b.WriteString(`}}`)
	body := []byte(b.String())

	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	_, conflict := ConflictingField(body)
	runtime.ReadMemStats(&after)
	require.False(t, conflict)
	require.Less(t, after.TotalAlloc-before.TotalAlloc, uint64(8*len(body)))
}

// 回归：字符串扫描对转义数量是线性的（此前每个转义都会重扫到字符串末尾，
// 20 万个 \n 约 0.56 s）。
func TestConflictingFieldManyEscapesIsLinear(t *testing.T) {
	body := []byte(`{"model":"m","input":"` + strings.Repeat(`\n`, 1<<20) + `\\","model":"x"}`)
	start := time.Now()
	got, conflict := ConflictingField(body)
	require.Less(t, time.Since(start), 100*time.Millisecond)
	require.True(t, conflict)
	require.Equal(t, "model", got)

	for _, tricky := range []string{
		`{"a":"\\","a":1}`,
		`{"a":"x\\\"y","a":1}`,
		`{"a":"\\\\\\\\","a":1}`,
		`{"a":"\"","a":1}`,
	} {
		got, conflict := ConflictingField([]byte(tricky))
		require.True(t, conflict, tricky)
		require.Equal(t, "a", got, tricky)
	}
}

func BenchmarkConflictingField(b *testing.B) {
	var sb strings.Builder
	_, _ = sb.WriteString(`{"model":"gpt-5.4","max_tokens":4096,"stream":true,"instructions":"sys","tools":[`)
	for i := 0; i < 40; i++ {
		if i > 0 {
			_, _ = sb.WriteString(",")
		}
		fmt.Fprintf(&sb, `{"name":"tool_%d","description":"%s","parameters":{"type":"object","properties":{"path":{"type":"string"},"content":{"type":"string"}},"required":["path"]}}`, i, strings.Repeat("d", 200))
	}
	_, _ = sb.WriteString(`],"messages":[`)
	for i := 0; i < 200; i++ {
		if i > 0 {
			_, _ = sb.WriteString(",")
		}
		fmt.Fprintf(&sb, `{"role":"user","content":[{"type":"text","text":"%s"}]}`, strings.Repeat("t", 1000))
	}
	_, _ = sb.WriteString(`]}`)
	body := []byte(sb.String())
	b.SetBytes(int64(len(body)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, conflict := ConflictingField(body); conflict {
			b.Fatal("unexpected conflict")
		}
	}
}
