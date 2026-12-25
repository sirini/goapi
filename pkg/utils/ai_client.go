package utils

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
	"github.com/openai/openai-go/v3/shared"
	"github.com/sirini/goapi/pkg/models"
)

const (
	aiWritingRequestTimeout = 45 * time.Second
	aiWritingMaxHTTPTimeout = 120 * time.Second
	aiMaxContentRunes       = 8000
	aiMaxSelectionRunes     = 2000
)

var (
	htmlBreakTagPattern = regexp.MustCompile(`(?i)</?(p|div|br|li|h[1-6]|blockquote|tr)[^>]*>`)
	htmlAnyTagPattern   = regexp.MustCompile(`<[^>]+>`)
)

type AiCompletionTokens struct {
	Model        string
	InputTokens  uint64
	OutputTokens uint64
}

type OpenAIClientConfig struct {
	APIKey             string
	BaseURL            string
	ReasoningEffort    string
	CustomHeaders      []models.AiCustomHeader
	InsecureSkipVerify bool
}

// NewOpenAIClient는 공식 OpenAI API 또는 사내 OpenAI 호환 엔드포인트 클라이언트를 생성한다.
func NewOpenAIClient(apiKey, baseURL string) openai.Client {
	return NewOpenAIClientWithConfig(OpenAIClientConfig{
		APIKey:  apiKey,
		BaseURL: baseURL,
	})
}

// NewOpenAIClientWithConfig는 커스텀 헤더와 사내 자체 서명 SSL(verify=False) 옵션을 포함한 클라이언트를 생성한다.
func NewOpenAIClientWithConfig(cfg OpenAIClientConfig) openai.Client {
	key := strings.TrimSpace(cfg.APIKey)
	endpoint := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	opts := make([]option.RequestOption, 0, 3+len(cfg.CustomHeaders))
	if key == "" && endpoint != "" {
		key = "nubo-compatible"
	}
	if key != "" {
		opts = append(opts, option.WithAPIKey(key))
	}
	if endpoint != "" {
		opts = append(opts, option.WithBaseURL(endpoint))
	}
	for _, header := range cfg.CustomHeaders {
		k := strings.TrimSpace(header.Key)
		v := strings.TrimSpace(header.Value)
		if k == "" || strings.ContainsAny(k+v, "\r\n") {
			continue
		}
		opts = append(opts, option.WithHeader(k, v))
	}
	if cfg.InsecureSkipVerify {
		var transport *http.Transport
		if base, ok := http.DefaultTransport.(*http.Transport); ok {
			transport = base.Clone()
		} else {
			transport = &http.Transport{}
		}
		if transport.TLSClientConfig == nil {
			transport.TLSClientConfig = &tls.Config{}
		} else {
			transport.TLSClientConfig = transport.TLSClientConfig.Clone()
		}
		transport.TLSClientConfig.InsecureSkipVerify = true
		opts = append(opts, option.WithHTTPClient(&http.Client{
			Transport: transport,
			Timeout:   aiWritingMaxHTTPTimeout,
		}))
	}
	return openai.NewClient(opts...)
}

// computeCompletionTokenBudget는 추론 모델의 reasoning 토큰과 실제 JSON 출력 토큰이
// max_completion_tokens를 공유하므로 effort 단계에 맞춰 충분한 여유 예산을 확보한다.
func computeCompletionTokenBudget(baseTokens int64, effort string) int64 {
	switch strings.ToLower(strings.TrimSpace(effort)) {
	case "minimal", "low":
		return baseTokens + 2048
	case "medium":
		return baseTokens + 4096
	case "high":
		return baseTokens + 8192
	case "xhigh", "max":
		return baseTokens + 12288
	default:
		return baseTokens
	}
}

func computeAiRequestTimeout(effort string) time.Duration {
	switch strings.ToLower(strings.TrimSpace(effort)) {
	case "high", "xhigh", "max":
		return 120 * time.Second
	case "medium":
		return 75 * time.Second
	default:
		return aiWritingRequestTimeout
	}
}

func isResponseFormatUnsupportedError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "response_format") || strings.Contains(msg, "json_object") {
		return true
	}
	var apiErr *openai.Error
	if errors.As(err, &apiErr) {
		raw := strings.ToLower(apiErr.RawJSON() + " " + apiErr.Message)
		return strings.Contains(raw, "response_format") || strings.Contains(raw, "json_object")
	}
	return false
}

func applyReasoningEffort(cc *openai.ChatCompletionNewParams, effort string, baseURL string) {
	switch strings.ToLower(strings.TrimSpace(effort)) {
	case "none":
		cc.ReasoningEffort = openai.ReasoningEffortNone
	case "minimal":
		cc.ReasoningEffort = openai.ReasoningEffortMinimal
	case "low":
		cc.ReasoningEffort = openai.ReasoningEffortLow
	case "medium":
		cc.ReasoningEffort = openai.ReasoningEffortMedium
	case "high":
		cc.ReasoningEffort = openai.ReasoningEffortHigh
	case "xhigh":
		cc.ReasoningEffort = openai.ReasoningEffortXhigh
	case "max":
		cc.ReasoningEffort = openai.ReasoningEffortMax
	case "auto":
		// 생략: reasoning_effort 파라미터를 지원하지 않는 호환 엔드포인트 안전 처리
	default:
		if strings.TrimSpace(baseURL) == "" {
			cc.ReasoningEffort = openai.ReasoningEffortNone
		}
	}
}

// StripHTMLForAI는 에디터 HTML에서 불필요한 태그를 제거해 토큰 낭비를 줄이고 읽기 좋은 평문을 만든다.
func StripHTMLForAI(raw string, maxRunes int) string {
	text := htmlBreakTagPattern.ReplaceAllString(raw, "\n")
	text = htmlAnyTagPattern.ReplaceAllString(text, "")
	text = html.UnescapeString(text)
	lines := strings.Split(text, "\n")
	cleaned := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.Join(strings.Fields(line), " ")
		if trimmed != "" {
			cleaned = append(cleaned, trimmed)
		}
	}
	result := strings.Join(cleaned, "\n")
	return truncateRunes(result, maxRunes)
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return s
	}
	runes := []rune(strings.TrimSpace(s))
	if len(runes) <= maxRunes {
		return string(runes)
	}
	return string(runes[:maxRunes])
}

func extractJSONObject(raw string) string {
	trimmed := strings.TrimSpace(raw)
	trimmed = strings.TrimPrefix(trimmed, "```json")
	trimmed = strings.TrimPrefix(trimmed, "```JSON")
	trimmed = strings.TrimPrefix(trimmed, "```")
	trimmed = strings.TrimSuffix(trimmed, "```")
	trimmed = strings.TrimSpace(trimmed)

	start := strings.Index(trimmed, "{")
	end := strings.LastIndex(trimmed, "}")
	if start >= 0 && end > start {
		return trimmed[start : end+1]
	}
	return trimmed
}

func isEnglishLocale(locale string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(locale)), "en")
}

func buildAiWritingPrompts(req models.AiAssistRequest) (systemPrompt, userPrompt string, maxTokens int64, err error) {
	en := isEnglishLocale(req.Locale)
	switch req.Action {
	case models.AI_ACTION_OUTLINE:
		topic := truncateRunes(req.Topic, 300)
		memo := truncateRunes(req.Memo, 1500)
		if topic == "" && memo == "" {
			return "", "", 0, fmt.Errorf("topic or memo is required")
		}
		if en {
			systemPrompt = `You are a thoughtful writing coach helping a community member overcome blank-page anxiety. Never write the entire article for them—preserve their personal voice. Return ONLY valid JSON with this exact schema:
{"titles":["3 concise title ideas"],"outline":[{"heading":"section heading","hint":"1 short prompt helping the author write in their own words"}],"openingIdeas":["2 distinct opening sentence ideas"]}`
			userPrompt = fmt.Sprintf("Board style: %s\nTopic: %s\nNotes/Memo:\n%s\n\nCreate 3-5 outline sections that are easy to fill in.", req.BoardType, topic, memo)
		} else {
			systemPrompt = `당신은 커뮤니티 작성자가 백지 공포를 넘기도록 돕는 다정한 글쓰기 코치입니다. 글을 대신 다 써주지 말고, 작성자 고유의 감성과 말투가 살아나도록 뼈대와 질문만 제시하세요. 반드시 아래 JSON 형식만 출력하세요(설명·코드블록 금지):
{"titles":["제목 아이디어 3개"],"outline":[{"heading":"소제목","hint":"작성자가 자기 이야기로 채울 수 있는 짧은 가이드 1문장"}],"openingIdeas":["부담 없이 시작할 수 있는 첫 문장 예시 2개"]}`
			userPrompt = fmt.Sprintf("게시판 성격: %s\n주제: %s\n메모/키워드:\n%s\n\n소제목 3~5개로 부담 없이 채울 수 있는 초안 뼈대를 제안해 주세요.", req.BoardType, topic, memo)
		}
		return systemPrompt, userPrompt, 1200, nil

	case models.AI_ACTION_REVIEW:
		title := truncateRunes(req.Title, 300)
		plain := StripHTMLForAI(req.Content, aiMaxContentRunes)
		if plain == "" {
			return "", "", 0, fmt.Errorf("draft content is required")
		}
		tagsLine := strings.Join(req.Tags, ", ")
		if en {
			systemPrompt = `You are a warm, sharp human editor reviewing a community draft. Respect the author's voice and emotional tone; suggest helpful improvements rather than rewriting everything. Return ONLY valid JSON with this exact schema:
{"summary":"1-2 sentence summary of the main point","encouragement":"1 warm specific compliment about what works well","spellingFixes":[{"original":"exact short phrase from draft","suggestion":"improved phrase","reason":"brief reason"}],"structureTips":["up to 4 actionable readability or flow suggestions"],"titleSuggestions":["up to 3 stronger title options"],"tagSuggestions":["up to 5 concise tags without #"]}`
			userPrompt = fmt.Sprintf("Board style: %s\nCurrent title: %s\nCurrent tags: %s\n\nDraft:\n%s", req.BoardType, title, tagsLine, plain)
		} else {
			systemPrompt = `당신은 커뮤니티 작성자의 초안을 검토하는 따뜻하고 예리한 편집자입니다. 작성자만의 감성과 문체를 해치지 않으면서 맞춤법, 어색한 표현, 논지와 가독성만 실용적으로 조언하세요. spellingFixes의 original은 반드시 원문에 실제로 등장하는 짧은 구절 그대로 적으세요. 반드시 아래 JSON 형식만 출력하세요(설명·코드블록 금지):
{"summary":"글의 핵심 요약 1~2문장","encouragement":"글에서 특히 좋았던 점에 대한 구체적이고 따뜻한 격려 1문장","spellingFixes":[{"original":"원문의 짧은 구절","suggestion":"다듬은 표현","reason":"간단한 이유"}],"structureTips":["논지·흐름·가독성 개선 팁 최대 4개"],"titleSuggestions":["제목 후보 최대 3개"],"tagSuggestions":["# 없는 핵심 태그 최대 5개"]}`
			userPrompt = fmt.Sprintf("게시판 성격: %s\n현재 제목: %s\n현재 태그: %s\n\n초안:\n%s", req.BoardType, title, tagsLine, plain)
		}
		return systemPrompt, userPrompt, 2000, nil

	case models.AI_ACTION_POLISH:
		selected := truncateRunes(req.SelectedText, aiMaxSelectionRunes)
		if selected == "" {
			return "", "", 0, fmt.Errorf("selected text is required")
		}
		toneDesc := describeAiTone(req.Tone, en)
		if en {
			systemPrompt = `You are a careful copyeditor polishing a short passage while keeping the author's original meaning and human voice. Return ONLY valid JSON with this exact schema:
{"polished":"the polished passage only","note":"1 short sentence explaining what was improved"}`
			userPrompt = fmt.Sprintf("Desired tone: %s\n\nPassage:\n%s", toneDesc, selected)
		} else {
			systemPrompt = `당신은 작성자의 원래 뜻과 사람다운 온기를 유지하면서 선택한 문장만 자연스럽게 다듬는 문장 코치입니다. 과장하거나 AI 티가 나는 미사여구는 피하세요. 반드시 아래 JSON 형식만 출력하세요(설명·코드블록 금지):
{"polished":"다듬어진 문장","note":"어떻게 개선했는지 짧은 설명 1문장"}`
			userPrompt = fmt.Sprintf("원하는 톤: %s\n\n선택한 문장:\n%s", toneDesc, selected)
		}
		return systemPrompt, userPrompt, 1000, nil

	case models.AI_ACTION_DEAL:
		return buildAiDealPrompts(req)

	default:
		return "", "", 0, fmt.Errorf("unsupported AI action: %s", req.Action)
	}
}

func describeAiTone(tone string, en bool) string {
	switch strings.ToLower(strings.TrimSpace(tone)) {
	case models.AI_TONE_ESSAY:
		if en {
			return "reflective personal essay, natural and evocative"
		}
		return "에세이 감성, 자연스럽고 여운이 남는 문체"
	case models.AI_TONE_INFORMATIVE:
		if en {
			return "clear informative sharing, well-structured and easy to scan"
		}
		return "정보 공유형, 명확하고 읽기 쉽게 정리된 문체"
	case models.AI_TONE_CONCISE:
		if en {
			return "concise and direct, trimming redundancy without losing warmth"
		}
		return "간결하고 담백하게, 군더더기만 줄인 문체"
	default:
		if en {
			return "warm, friendly community voice"
		}
		return "따뜻하고 자연스러운 커뮤니티 문체"
	}
}

// RunAiWritingAssist는 OpenAI 또는 OpenAI 호환 API를 호출해 구조화된 글쓰기 보조 결과를 반환한다.
func RunAiWritingAssist(
	ctx context.Context,
	clientCfg OpenAIClientConfig,
	model string,
	req models.AiAssistRequest,
) (*models.AiAssistResponse, AiCompletionTokens, error) {
	systemPrompt, userPrompt, baseMaxTokens, err := buildAiWritingPrompts(req)
	if err != nil {
		return nil, AiCompletionTokens{}, err
	}

	tc, cancel := context.WithTimeout(ctx, computeAiRequestTimeout(clientCfg.ReasoningEffort))
	defer cancel()

	userMessage := openai.UserMessage(userPrompt)
	if req.Deal != nil && req.Deal.Image != "" {
		userMessage = openai.UserMessage([]openai.ChatCompletionContentPartUnionParam{
			openai.TextContentPart(userPrompt),
			openai.ImageContentPart(openai.ChatCompletionContentPartImageImageURLParam{URL: req.Deal.Image}),
		})
	}
	client := NewOpenAIClientWithConfig(clientCfg)
	jsonFormat := shared.NewResponseFormatJSONObjectParam()
	cc := openai.ChatCompletionNewParams{
		Messages: []openai.ChatCompletionMessageParamUnion{
			openai.SystemMessage(systemPrompt),
			userMessage,
		},
		Model:               model,
		MaxCompletionTokens: openai.Int(computeCompletionTokenBudget(baseMaxTokens, clientCfg.ReasoningEffort)),
		ResponseFormat: openai.ChatCompletionNewParamsResponseFormatUnion{
			OfJSONObject: &jsonFormat,
		},
	}
	applyReasoningEffort(&cc, clientCfg.ReasoningEffort, clientCfg.BaseURL)

	resp, err := client.Chat.Completions.New(tc, cc)
	if err != nil && isResponseFormatUnsupportedError(err) {
		cc.ResponseFormat = openai.ChatCompletionNewParamsResponseFormatUnion{}
		resp, err = client.Chat.Completions.New(tc, cc)
	}
	if err != nil {
		return nil, AiCompletionTokens{}, err
	}
	if len(resp.Choices) == 0 {
		return nil, AiCompletionTokens{}, fmt.Errorf("ai response has no choices")
	}

	content := strings.TrimSpace(resp.Choices[0].Message.Content)
	if content == "" {
		if resp.Choices[0].FinishReason == "length" {
			return nil, AiCompletionTokens{}, fmt.Errorf("ai response ran out of completion tokens while reasoning; try lowering reasoning effort")
		}
		return nil, AiCompletionTokens{}, fmt.Errorf("ai returned an empty response")
	}

	raw := extractJSONObject(content)
	tokens := AiCompletionTokens{
		Model:        resp.Model,
		InputTokens:  uint64(maxInt64(resp.Usage.PromptTokens, 0)),
		OutputTokens: uint64(maxInt64(resp.Usage.CompletionTokens, 0)),
	}
	if tokens.Model == "" {
		tokens.Model = model
	}

	out, err := parseAiAssistJSON(req.Action, tokens.Model, raw)
	if err != nil {
		if resp.Choices[0].FinishReason == "length" {
			return nil, tokens, fmt.Errorf("ai response was truncated before completing JSON; try lowering reasoning effort")
		}
		return nil, tokens, err
	}
	return out, tokens, nil
}

// TestAiConnection은 관리자 화면에서 현재 엔드포인트·헤더·SSL·모델 조합을 즉시 점검한다.
func TestAiConnection(ctx context.Context, clientCfg OpenAIClientConfig, model string) models.AdminAiTestResult {
	started := time.Now()
	timeout := 20 * time.Second
	if computeAiRequestTimeout(clientCfg.ReasoningEffort) > aiWritingRequestTimeout {
		timeout = 45 * time.Second
	}
	tc, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	client := NewOpenAIClientWithConfig(clientCfg)
	cc := openai.ChatCompletionNewParams{
		Messages: []openai.ChatCompletionMessageParamUnion{
			openai.UserMessage("Reply with OK."),
		},
		Model:               model,
		MaxCompletionTokens: openai.Int(computeCompletionTokenBudget(64, clientCfg.ReasoningEffort)),
	}
	applyReasoningEffort(&cc, clientCfg.ReasoningEffort, clientCfg.BaseURL)

	resp, err := client.Chat.Completions.New(tc, cc)
	latency := time.Since(started).Milliseconds()
	if err != nil {
		return models.AdminAiTestResult{
			OK:        false,
			Model:     model,
			LatencyMs: latency,
			Error:     err.Error(),
		}
	}
	reply := ""
	if len(resp.Choices) > 0 {
		reply = strings.TrimSpace(resp.Choices[0].Message.Content)
	}
	respModel := resp.Model
	if respModel == "" {
		respModel = model
	}
	return models.AdminAiTestResult{
		OK:        true,
		Model:     respModel,
		LatencyMs: latency,
		Reply:     reply,
	}
}

func parseAiAssistJSON(action, model, raw string) (*models.AiAssistResponse, error) {
	res := &models.AiAssistResponse{
		Action: action,
		Model:  model,
	}
	switch action {
	case models.AI_ACTION_OUTLINE:
		var parsed models.AiOutlineResult
		if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
			return nil, fmt.Errorf("invalid outline response JSON: %w", err)
		}
		if parsed.Titles == nil {
			parsed.Titles = []string{}
		}
		if parsed.Outline == nil {
			parsed.Outline = []models.AiOutlineSection{}
		}
		if parsed.OpeningIdeas == nil {
			parsed.OpeningIdeas = []string{}
		}
		res.Outline = &parsed
	case models.AI_ACTION_REVIEW:
		var parsed models.AiReviewResult
		if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
			return nil, fmt.Errorf("invalid review response JSON: %w", err)
		}
		if parsed.SpellingFixes == nil {
			parsed.SpellingFixes = []models.AiSpellingFix{}
		}
		if parsed.StructureTips == nil {
			parsed.StructureTips = []string{}
		}
		if parsed.TitleSuggestions == nil {
			parsed.TitleSuggestions = []string{}
		}
		if parsed.TagSuggestions == nil {
			parsed.TagSuggestions = []string{}
		}
		res.Review = &parsed
	case models.AI_ACTION_POLISH:
		var parsed models.AiPolishResult
		if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
			return nil, fmt.Errorf("invalid polish response JSON: %w", err)
		}
		res.Polish = &parsed
	case models.AI_ACTION_DEAL:
		var parsed models.AiDealResult
		if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
			return nil, fmt.Errorf("invalid deal response JSON: %w", err)
		}
		res.Deal = &parsed
	default:
		return nil, fmt.Errorf("unsupported AI action: %s", action)
	}
	return res, nil
}

func maxInt64(v, floor int64) int64 {
	if v < floor {
		return floor
	}
	return v
}
