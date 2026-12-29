package service

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"strings"

	"github.com/tidwall/gjson"
)

func ExtractContentModerationText(protocol string, body []byte) string {
	return ExtractContentModerationInput(protocol, body).Text
}

func ExtractContentModerationInput(protocol string, body []byte) ContentModerationInput {
	return extractContentModerationInput(protocol, body, true)
}

// Keyword checks share semantic moderation's current-user boundaries, but must
// inspect client-supplied reminder blocks as ordinary user text.
func extractContentModerationKeywordText(protocol string, body []byte) string {
	return extractContentModerationInput(protocol, body, false).Text
}

type moderationTextCollector struct {
	filterReminders bool
	keywordParts    *[]string
}

func extractContentModerationInput(protocol string, body []byte, filterReminders bool) ContentModerationInput {
	return extractContentModerationInputCore(protocol, body, filterReminders, true, nil)
}

// extractContentModerationInputFast 单次遍历请求体，同时产出语义审核输入（过滤 <system-reminder>）与本地关键词文本（保留 <system-reminder>）。
func extractContentModerationInputFast(protocol string, body []byte, includeKeywords, includeImages bool) (ContentModerationInput, string) {
	var kwParts []string
	var kwPtr *[]string
	if includeKeywords {
		kwPtr = &kwParts
	}
	content := extractContentModerationInputCore(protocol, body, true, includeImages, kwPtr)
	return content, normalizeContentModerationText(strings.Join(kwParts, "\n"))
}

func extractContentModerationInputCore(protocol string, body []byte, filterReminders, includeImages bool, keywordParts *[]string) ContentModerationInput {
	collector := moderationTextCollector{filterReminders: filterReminders, keywordParts: keywordParts}
	if len(body) == 0 || !gjson.ValidBytes(body) {
		return ContentModerationInput{}
	}
	var parts []string
	var images []string
	var imagesPtr *[]string
	if includeImages {
		imagesPtr = &images
	}
	switch protocol {
	case ContentModerationProtocolOpenAIChat:
		collector.collectLastRoleMessage(gjson.GetBytes(body, "messages"), "user", &parts, imagesPtr)
	case ContentModerationProtocolOpenAIResponses:
		collector.collectLastResponsesInput(gjson.GetBytes(body, "input"), &parts, imagesPtr)
	default:
		collector.collectLastResponsesInput(gjson.GetBytes(body, "input"), &parts, imagesPtr)
		collector.collectLastRoleMessage(gjson.GetBytes(body, "messages"), "user", &parts, imagesPtr)
	}
	out := ContentModerationInput{
		Text:   normalizeContentModerationText(strings.Join(parts, "\n")),
		Images: normalizeModerationImages(images),
	}
	if filterReminders {
		out.Normalize()
	}
	return out
}

func lastJSONArrayElement(arr gjson.Result) (gjson.Result, bool) {
	var last gjson.Result
	var found bool
	arr.ForEach(func(_, item gjson.Result) bool {
		last = item
		found = true
		return true
	})
	return last, found
}

func (collector moderationTextCollector) collectLastRoleMessage(messages gjson.Result, role string, parts *[]string, images *[]string) {
	if !messages.IsArray() {
		return
	}
	last, ok := lastJSONArrayElement(messages)
	if !ok {
		return
	}
	if strings.ToLower(strings.TrimSpace(last.Get("role").String())) != role {
		return
	}
	var candidate []string
	var candidateKeywords []string
	var candidateImages []string
	sub := moderationTextCollector{filterReminders: collector.filterReminders}
	if collector.keywordParts != nil {
		sub.keywordParts = &candidateKeywords
	}
	var candidateImagesPtr *[]string
	if images != nil {
		candidateImagesPtr = &candidateImages
	}
	sub.collectContentValue(last.Get("content"), &candidate, candidateImagesPtr)
	hasText := normalizeContentModerationText(strings.Join(candidate, "\n")) != "" ||
		(len(candidateKeywords) > 0 && normalizeContentModerationText(strings.Join(candidateKeywords, "\n")) != "")
	if !hasText && len(candidateImages) == 0 {
		return
	}
	*parts = append(*parts, candidate...)
	if collector.keywordParts != nil && len(candidateKeywords) > 0 {
		*collector.keywordParts = append(*collector.keywordParts, candidateKeywords...)
	}
	if images != nil {
		*images = append(*images, candidateImages...)
	}
}

func (collector moderationTextCollector) collectLastResponsesInput(input gjson.Result, parts *[]string, images *[]string) {
	switch {
	case !input.Exists():
		return
	case input.Type == gjson.String:
		collector.addModerationText(parts, input.String())
	case input.IsArray():
		last, ok := lastResponsesTurnItem(input)
		if !ok {
			return
		}
		collector.collectSingleResponsesItem(last, parts, images)
	case input.IsObject():
		collector.collectSingleResponsesItem(input, parts, images)
	}
}

// lastResponsesTurnItem returns the last input item that belongs to the
// conversation turn. A client may append a configuration_update item after the user
// message, and clients may append system/developer messages; neither starts a
// new model/tool turn, so they must not hide the latest user input. Requests
// that end with assistant output or tool items are still returned as-is.
func lastResponsesTurnItem(input gjson.Result) (gjson.Result, bool) {
	var last gjson.Result
	var found bool
	input.ForEach(func(_, item gjson.Result) bool {
		if isResponsesNonTurnItem(item) {
			return true
		}
		last = item
		found = true
		return true
	})
	return last, found
}

func isResponsesNonTurnItem(item gjson.Result) bool {
	if strings.ToLower(strings.TrimSpace(item.Get("type").String())) == "configuration_update" {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(item.Get("role").String())) {
	case "system", "developer":
		return true
	}
	return false
}

func (collector moderationTextCollector) collectSingleResponsesItem(item gjson.Result, parts *[]string, images *[]string) {
	role := strings.ToLower(strings.TrimSpace(item.Get("role").String()))
	if role != "" && role != "user" {
		return
	}
	var candidate []string
	var candidateKeywords []string
	var candidateImages []string
	sub := moderationTextCollector{filterReminders: collector.filterReminders}
	if collector.keywordParts != nil {
		sub.keywordParts = &candidateKeywords
	}
	var candidateImagesPtr *[]string
	if images != nil {
		candidateImagesPtr = &candidateImages
	}
	sub.collectContentValue(item.Get("content"), &candidate, candidateImagesPtr)
	if item.Get("type").String() == "input_text" || item.Get("text").Exists() {
		sub.collectContentValue(item, &candidate, candidateImagesPtr)
	}
	hasRawText := normalizeContentModerationText(strings.Join(candidate, "\n")) != "" ||
		(len(candidateKeywords) > 0 && normalizeContentModerationText(strings.Join(candidateKeywords, "\n")) != "")
	if !hasRawText && len(candidateImages) == 0 {
		if collector.filterReminders && collector.keywordParts == nil {
			rawCheck := moderationTextCollector{}
			var rawParts []string
			rawCheck.collectContentValue(item.Get("content"), &rawParts, nil)
			if item.Get("type").String() == "input_text" || item.Get("text").Exists() {
				rawCheck.collectContentValue(item, &rawParts, nil)
			}
			hasRawText = normalizeContentModerationText(strings.Join(rawParts, "\n")) != ""
		}
		if !hasRawText {
			return
		}
	}
	*parts = append(*parts, candidate...)
	if collector.keywordParts != nil && len(candidateKeywords) > 0 {
		*collector.keywordParts = append(*collector.keywordParts, candidateKeywords...)
	}
	if images != nil && len(candidateImages) > 0 {
		*images = append(*images, candidateImages...)
	}
}

func (collector moderationTextCollector) collectContentValue(value gjson.Result, parts *[]string, images *[]string) {
	switch {
	case !value.Exists():
		return
	case value.Type == gjson.String:
		collector.addModerationText(parts, value.String())
	case value.IsArray():
		value.ForEach(func(_, item gjson.Result) bool {
			collector.collectContentValue(item, parts, images)
			return true
		})
	case value.IsObject():
		typ := strings.ToLower(strings.TrimSpace(value.Get("type").String()))
		if images != nil {
			addModerationImage(images, value.Get("image_url.url").String())
			addModerationImage(images, value.Get("image_url").String())
			addModerationImage(images, value.Get("url").String())
			addModerationImage(images, value.Get("uri").String())
			addModerationImage(images, value.Get("file_uri").String())
			addModerationImage(images, value.Get("fileUri").String())
			// Anthropic URL image sources ({"type":"url","url":...}) are forwarded
			// upstream as-is, so they must be moderated like any other image URL.
			addModerationImage(images, value.Get("source.url").String())
			addModerationImageData(images, value.Get("source.media_type").String(), value.Get("source.data").String())
			addModerationImageData(images, value.Get("source.mediaType").String(), value.Get("source.data").String())
			addModerationImageData(images, value.Get("media_type").String(), value.Get("data").String())
			addModerationImageData(images, value.Get("mime_type").String(), value.Get("data").String())
			addModerationImageData(images, value.Get("mimeType").String(), value.Get("data").String())
			addModerationImage(images, value.Get("source.data").String())
			addModerationImage(images, value.Get("data").String())
			addModerationImage(images, value.Get("base64").String())
		}
		switch typ {
		case "", "text", "input_text", "message":
			if value.Get("text").Exists() {
				collector.addModerationText(parts, value.Get("text").String())
			}
			if value.Get("content").Exists() {
				collector.collectContentValue(value.Get("content"), parts, images)
			}
		case "image_url", "input_image", "image":
		}
	}
}

func addModerationImageData(images *[]string, mimeType string, data string) {
	mimeType = strings.TrimSpace(mimeType)
	data = strings.TrimSpace(data)
	if mimeType == "" || data == "" {
		return
	}
	addModerationImage(images, fmt.Sprintf("data:%s;base64,%s", mimeType, data))
}

func addModerationImage(images *[]string, image string) {
	image = strings.TrimSpace(image)
	if image == "" {
		return
	}
	if strings.HasPrefix(image, "data:") || strings.HasPrefix(image, "http://") || strings.HasPrefix(image, "https://") {
		*images = append(*images, image)
	}
}

func normalizeModerationImages(images []string) []string {
	out := make([]string, 0, len(images))
	seen := make(map[string]struct{}, len(images))
	for _, image := range images {
		image = strings.TrimSpace(image)
		if image == "" {
			continue
		}
		if _, ok := seen[image]; ok {
			continue
		}
		seen[image] = struct{}{}
		out = append(out, image)
	}
	return out
}

func limitContentModerationImages(images []string) []string {
	if len(images) <= maxContentModerationInputImages {
		return images
	}
	idx, err := rand.Int(rand.Reader, big.NewInt(int64(len(images))))
	if err != nil {
		return images[:maxContentModerationInputImages]
	}
	return []string{images[int(idx.Int64())]}
}

func (collector moderationTextCollector) addModerationText(parts *[]string, text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	if collector.keywordParts != nil {
		*collector.keywordParts = append(*collector.keywordParts, text)
	}
	if collector.filterReminders && strings.Contains(text, "<system-reminder>") {
		return
	}
	*parts = append(*parts, text)
}

func normalizeContentModerationText(text string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(text)), " ")
}

func InferContentModerationProtocol(endpoint string, body []byte) string {
	if strings.HasSuffix(strings.TrimRight(endpoint, "/"), "/chat/completions") || (endpoint == "" && gjson.GetBytes(body, "messages").Exists()) {
		return ContentModerationProtocolOpenAIChat
	}
	return ContentModerationProtocolOpenAIResponses
}

// ExtractPostModerationAuditText extracts human-readable audit evidence from a
// request body AFTER an upstream safety/cyber/safeguard hit.
//
// Unlike pre-request ExtractContentModerationText (which intentionally inspects
// only the final item when it is a direct user message to avoid re-moderating
// every tool-loop turn), post-upstream audit walks backwards to recover the
// latest user prompt even when the blocked turn ended on a tool output, and
// attaches a concise trailing [Tool Output] excerpt when present. It also
// unwraps Responses WebSocket response.create envelopes.
func ExtractPostModerationAuditText(protocol string, body []byte) string {
	if len(body) == 0 {
		return ""
	}
	root := openAIRequestPayloadView(body)
	if !root.Exists() || !root.IsObject() {
		return ""
	}
	if strings.TrimSpace(protocol) == "" {
		protocol = InferContentModerationProtocol("", body)
	}

	var latestUserText string
	var trailingToolText string

	switch protocol {
	case ContentModerationProtocolOpenAIChat:
		latestUserText, trailingToolText = extractPostAuditOpenAIChat(root.Get("messages"))
	case ContentModerationProtocolOpenAIResponses:
		latestUserText, trailingToolText = extractPostAuditOpenAIResponses(root.Get("input"))
		if latestUserText == "" && trailingToolText == "" && root.Get("messages").Exists() {
			latestUserText, trailingToolText = extractPostAuditOpenAIChat(root.Get("messages"))
		}
	default:
		latestUserText, trailingToolText = extractPostAuditOpenAIResponses(root.Get("input"))
		if latestUserText == "" && trailingToolText == "" {
			latestUserText, trailingToolText = extractPostAuditOpenAIChat(root.Get("messages"))
		}

	}

	latestUserText = cleanPostAuditMultilineText(latestUserText)
	trailingToolText = cleanPostAuditMultilineText(trailingToolText)

	switch {
	case latestUserText != "" && trailingToolText != "":
		const userBudget = 2600
		const toolBudget = 1200
		return trimRunes(latestUserText, userBudget) + "\n\n[Tool Output]\n" + trimRunes(trailingToolText, toolBudget)
	case latestUserText != "":
		return latestUserText
	case trailingToolText != "":
		return "[Tool Output]\n" + trailingToolText
	default:
		return ""
	}
}

func extractPostAuditOpenAIChat(messages gjson.Result) (string, string) {
	if !messages.IsArray() {
		return "", ""
	}
	arr := messages.Array()
	var latestUser, trailingTool string
	for i := len(arr) - 1; i >= 0; i-- {
		msg := arr[i]
		role := strings.ToLower(strings.TrimSpace(msg.Get("role").String()))
		switch role {
		case "tool", "function":
			if trailingTool == "" && latestUser == "" {
				var toolParts []string
				collectPostAuditFlexibleText(msg.Get("content"), &toolParts, false)
				trailingTool = cleanPostAuditMultilineText(strings.Join(toolParts, "\n"))
			}
		case "user":
			var filteredParts, rawParts []string
			collectPostAuditFlexibleText(msg.Get("content"), &filteredParts, true)
			userText := cleanPostAuditMultilineText(strings.Join(filteredParts, "\n"))
			if userText == "" {
				collectPostAuditFlexibleText(msg.Get("content"), &rawParts, false)
				userText = cleanPostAuditMultilineText(strings.Join(rawParts, "\n"))
			}
			if userText != "" {
				latestUser = userText
				return latestUser, trailingTool
			}
		}
	}
	return latestUser, trailingTool
}

func extractPostAuditOpenAIResponses(input gjson.Result) (string, string) {
	switch {
	case !input.Exists():
		return "", ""
	case input.Type == gjson.String:
		return cleanPostAuditMultilineText(input.String()), ""
	case input.IsObject():
		return extractPostAuditSingleResponsesItem(input)
	case input.IsArray():
		arr := input.Array()
		var latestUser, trailingTool string
		for i := len(arr) - 1; i >= 0; i-- {
			userText, toolText := extractPostAuditSingleResponsesItem(arr[i])
			if trailingTool == "" && latestUser == "" && toolText != "" {
				trailingTool = toolText
			}
			if userText != "" {
				latestUser = userText
				break
			}
		}
		return latestUser, trailingTool
	default:
		return "", ""
	}
}

func extractPostAuditSingleResponsesItem(item gjson.Result) (string, string) {
	if item.Type == gjson.String {
		return cleanPostAuditMultilineText(item.String()), ""
	}
	if !item.IsObject() {
		return "", ""
	}
	typ := strings.ToLower(strings.TrimSpace(item.Get("type").String()))
	role := strings.ToLower(strings.TrimSpace(item.Get("role").String()))

	switch typ {
	case "function_call_output", "custom_tool_call_output", "computer_call_output":
		var toolParts []string
		collectPostAuditFlexibleText(item.Get("output"), &toolParts, false)
		return "", cleanPostAuditMultilineText(strings.Join(toolParts, "\n"))
	case "function_call", "tool_call", "custom_tool_call", "computer_call", "reasoning", "output_text", "item_reference":
		return "", ""
	}
	if role == "tool" || role == "function" {
		var toolParts []string
		collectPostAuditFlexibleText(item.Get("content"), &toolParts, false)
		if len(toolParts) == 0 {
			collectPostAuditFlexibleText(item.Get("output"), &toolParts, false)
		}
		return "", cleanPostAuditMultilineText(strings.Join(toolParts, "\n"))
	}
	if role != "" && role != "user" {
		return "", ""
	}

	var filteredParts, rawParts []string
	collectPostAuditFlexibleText(item.Get("content"), &filteredParts, true)
	if typ == "input_text" || item.Get("text").Exists() {
		collectPostAuditFlexibleText(item.Get("text"), &filteredParts, true)
	}
	userText := cleanPostAuditMultilineText(strings.Join(filteredParts, "\n"))
	if userText == "" {
		collectPostAuditFlexibleText(item.Get("content"), &rawParts, false)
		if typ == "input_text" || item.Get("text").Exists() {
			collectPostAuditFlexibleText(item.Get("text"), &rawParts, false)
		}
		userText = cleanPostAuditMultilineText(strings.Join(rawParts, "\n"))
	}
	return userText, ""
}

func collectPostAuditFlexibleText(value gjson.Result, parts *[]string, filterReminders bool) {
	switch {
	case !value.Exists():
		return
	case value.Type == gjson.String:
		raw := strings.TrimSpace(value.String())
		if raw == "" {
			return
		}
		if filterReminders && strings.Contains(raw, "<system-reminder>") {
			return
		}
		*parts = append(*parts, raw)
	case value.IsArray():
		value.ForEach(func(_, item gjson.Result) bool {
			collectPostAuditFlexibleText(item, parts, filterReminders)
			return true
		})
	case value.IsObject():
		typ := strings.ToLower(strings.TrimSpace(value.Get("type").String()))
		switch typ {
		case "image_url", "input_image", "image":
			return
		case "tool_result":
			collectPostAuditFlexibleText(value.Get("content"), parts, filterReminders)
		default:
			if value.Get("text").Exists() {
				collectPostAuditFlexibleText(value.Get("text"), parts, filterReminders)
			}
			if value.Get("content").Exists() {
				collectPostAuditFlexibleText(value.Get("content"), parts, filterReminders)
			}
			if value.Get("output").Exists() {
				collectPostAuditFlexibleText(value.Get("output"), parts, filterReminders)
			}
		}
	}
}

func cleanPostAuditMultilineText(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	emptyRun := 0
	for _, line := range lines {
		trimmedRight := strings.TrimRight(line, " \t")
		if strings.TrimSpace(trimmedRight) == "" {
			emptyRun++
			if emptyRun <= 1 && len(out) > 0 {
				out = append(out, "")
			}
			continue
		}
		emptyRun = 0
		out = append(out, trimmedRight)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}
