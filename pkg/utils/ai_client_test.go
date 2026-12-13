package utils

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sirini/goapi/pkg/models"
)

func TestStripHTMLForAICleansMarkupAndPreservesParagraphs(t *testing.T) {
	raw := `<h2>나의 첫 기록</h2><p>안녕하세요 &amp; <strong>반갑습니다</strong>.</p><p>두 번째 문단입니다.</p>`
	got := StripHTMLForAI(raw, 500)
	if strings.Contains(got, "<") {
		t.Fatalf("HTML tag leaked: %q", got)
	}
	if !strings.Contains(got, "나의 첫 기록") || !strings.Contains(got, "안녕하세요 & 반갑습니다.") || !strings.Contains(got, "두 번째 문단입니다.") {
		t.Fatalf("unexpected cleaned text: %q", got)
	}
}

func TestExtractJSONObjectStripsCodeFences(t *testing.T) {
	raw := "```json\n{\"polished\":\"자연스러운 문장\",\"note\":\"어미를 정리했습니다.\"}\n```"
	out, err := parseAiAssistJSON(models.AI_ACTION_POLISH, "gpt-6-luna", extractJSONObject(raw))
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	if out.Polish == nil || out.Polish.Polished != "자연스러운 문장" {
		t.Fatalf("unexpected polish output: %+v", out.Polish)
	}
}

func TestParseAiAssistJSONHandlesOutlineAndReview(t *testing.T) {
	outlineRaw := `{"titles":["겨울 바다 산책"],"outline":[{"heading":"출발","hint":"왜 바다에 갔는지 적어보세요"}],"openingIdeas":["차가운 바람이 불던 날이었다."]}`
	outlineOut, err := parseAiAssistJSON(models.AI_ACTION_OUTLINE, "gpt-6-luna", outlineRaw)
	if err != nil {
		t.Fatalf("outline parse failed: %v", err)
	}
	if outlineOut.Outline == nil || len(outlineOut.Outline.Outline) != 1 || outlineOut.Outline.Outline[0].Heading != "출발" {
		t.Fatalf("unexpected outline output: %+v", outlineOut.Outline)
	}

	reviewRaw := `{"summary":"짧은 요약","encouragement":"솔직한 문장이 좋아요","spellingFixes":[{"original":"되서","suggestion":"돼서","reason":"되어서의 준말"}],"structureTips":["소제목을 넣어보세요"],"titleSuggestions":["더 선명한 제목"],"tagSuggestions":["에세이","일상"]}`
	reviewOut, err := parseAiAssistJSON(models.AI_ACTION_REVIEW, "gpt-6-luna", reviewRaw)
	if err != nil {
		t.Fatalf("review parse failed: %v", err)
	}
	if reviewOut.Review == nil || len(reviewOut.Review.SpellingFixes) != 1 || reviewOut.Review.SpellingFixes[0].Suggestion != "돼서" {
		t.Fatalf("unexpected review output: %+v", reviewOut.Review)
	}
}

func TestOpenAICompatibleClientSupportsSelfSignedTLSAndCustomHeaders(t *testing.T) {
	var receivedTenant, receivedApp, receivedEffort string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedTenant = r.Header.Get("X-Corp-Tenant")
		receivedApp = r.Header.Get("X-App-Id")
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		if v, ok := payload["reasoning_effort"].(string); ok {
			receivedEffort = v
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"chatcmpl-1","object":"chat.completion","model":"corp-llm","choices":[{"index":0,"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":2}}`))
	}))
	defer server.Close()

	// Without InsecureSkipVerify, self-signed TLS must fail.
	strictRes := TestAiConnection(context.Background(), OpenAIClientConfig{
		APIKey:             "corp-key",
		BaseURL:            server.URL + "/v1",
		InsecureSkipVerify: false,
	}, "corp-llm")
	if strictRes.OK {
		t.Fatal("expected strict TLS check to reject self-signed certificate")
	}

	// With InsecureSkipVerify + CustomHeaders + ReasoningEffort, connection succeeds cleanly.
	corpRes := TestAiConnection(context.Background(), OpenAIClientConfig{
		APIKey:          "corp-key",
		BaseURL:         server.URL + "/v1",
		ReasoningEffort: "low",
		CustomHeaders: []models.AiCustomHeader{
			{Key: "X-Corp-Tenant", Value: "rnd-team"},
			{Key: "X-App-Id", Value: "nubo-intranet"},
		},
		InsecureSkipVerify: true,
	}, "corp-llm")
	if !corpRes.OK || corpRes.Reply != "OK" {
		t.Fatalf("expected corporate self-signed TLS connection to succeed, got: %+v", corpRes)
	}
	if receivedTenant != "rnd-team" || receivedApp != "nubo-intranet" || receivedEffort != "low" {
		t.Fatalf("headers/effort mismatch: tenant=%q app=%q effort=%q", receivedTenant, receivedApp, receivedEffort)
	}
}

func TestHighReasoningEffortAllocatesTokenHeadroomAndFallsBackWithoutResponseFormat(t *testing.T) {
	if got := computeCompletionTokenBudget(2000, "high"); got < 10000 {
		t.Fatalf("high reasoning budget too small: %d", got)
	}
	if got := computeCompletionTokenBudget(2000, "none"); got != 2000 {
		t.Fatalf("none reasoning budget = %d, want 2000", got)
	}

	attempts := 0
	var lastMaxTokens float64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		var payload map[string]any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		if v, ok := payload["max_completion_tokens"].(float64); ok {
			lastMaxTokens = v
		}
		if attempts == 1 && payload["response_format"] != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"response_format json_object is not supported"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"chatcmpl-2","object":"chat.completion","model":"gpt-6-luna","choices":[{"index":0,"message":{"role":"assistant","content":"{\"summary\":\"요약\",\"encouragement\":\"좋아요\",\"spellingFixes\":[],\"structureTips\":[],\"titleSuggestions\":[],\"tagSuggestions\":[]}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":120,"completion_tokens":80}}`))
	}))
	defer server.Close()

	res, _, err := RunAiWritingAssist(context.Background(), OpenAIClientConfig{
		APIKey:          "test-key",
		BaseURL:         server.URL + "/v1",
		ReasoningEffort: "high",
	}, "gpt-6-luna", models.AiAssistRequest{
		Action:  models.AI_ACTION_REVIEW,
		Title:   "테스트",
		Content: "<p>초안 내용입니다.</p>",
	})
	if err != nil {
		t.Fatalf("RunAiWritingAssist failed: %v", err)
	}
	if attempts != 2 {
		t.Fatalf("expected fallback retry without response_format, attempts=%d", attempts)
	}
	if lastMaxTokens < 10000 {
		t.Fatalf("expected high reasoning max_completion_tokens >= 10000, got %v", lastMaxTokens)
	}
	if res.Review == nil || res.Review.Summary != "요약" {
		t.Fatalf("unexpected review response: %+v", res.Review)
	}
}
