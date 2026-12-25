package utils

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sirini/goapi/pkg/models"
)

func TestTidyAiDealDropsPricesThatAreNotInTheSources(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	input := models.AiDealInput{ShopPage: "Current price: 374400 KRW\nwas 748,703원"}
	good := models.AiDealResult{Price: 374400, OriginalPrice: 748703, Currency: "krw", Ends: "2026-12-31T23:59", Tags: []string{" ", "키보드"}}
	TidyAiDeal(&good, input, now)
	if good.Price != 374400 || good.OriginalPrice != 748703 || good.Currency != "KRW" || good.Ends != "2026-12-31T23:59" || len(good.Tags) != 1 {
		t.Fatalf("valid values were lost: %+v", good)
	}
	invented := models.AiDealResult{Price: 299000, OriginalPrice: 748703, Currency: "KRW", Ends: "2020-01-01T00:00"}
	TidyAiDeal(&invented, input, now)
	if invented.Price != 0 || invented.OriginalPrice != 0 || invented.Currency != "" || invented.Ends != "" {
		t.Fatalf("invented values were kept: %+v", invented)
	}
	input.Image = "data:image/png;base64,AAAA"
	seen := models.AiDealResult{Price: 299000, Currency: "KRW"}
	if TidyAiDeal(&seen, input, now); seen.Price != 299000 {
		t.Fatalf("a price from the screenshot was dropped: %+v", seen)
	}
}

func TestCheckAiImage(t *testing.T) {
	for raw, valid := range map[string]bool{
		"": true, "data:image/jpeg;base64,AAAA": true, "https://example.com/a.png": false, "data:image/svg+xml;base64,AAAA": false,
		"data:image/png;base64,??": false, "data:image/png;base64," + strings.Repeat("A", maxAiImageLength): false,
	} {
		if err := CheckAiImage(raw); (err == nil) != valid {
			t.Errorf("CheckAiImage(%.40q) = %v", raw, err)
		}
	}
}

func TestRunAiDealSendsSourcesAndScreenshot(t *testing.T) {
	var request struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &request)
		w.Header().Set("Content-Type", "application/json")
		answer, _ := json.Marshal(`{"title":"제목","price":"374,400원","originalPrice":748703,"currency":"KRW","model":"One","highlights":null,"warnings":["연결 방식이 다릅니다"]}`)
		_, _ = w.Write([]byte(`{"id":"1","object":"chat.completion","model":"m","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":` + string(answer) + `}}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`))
	}))
	defer server.Close()
	response, tokens, err := RunAiWritingAssist(context.Background(), OpenAIClientConfig{BaseURL: server.URL}, "m", models.AiAssistRequest{
		Action: models.AI_ACTION_DEAL, Title: "내가 쓴 제목", Locale: "ko",
		Deal: &models.AiDealInput{ShopPage: "Page title: One", Image: "data:image/png;base64,AAAA", Current: "연결: 무선"},
	})
	if err != nil || response.Deal == nil || response.Deal.Price != 374400 || len(response.Deal.Warnings) != 1 || tokens.InputTokens != 10 {
		t.Fatalf("result = %+v, %+v, %v", response, tokens, err)
	}
	content := string(request.Messages[1].Content)
	for _, want := range []string{"Page title: One", "내가 쓴 제목", "연결: 무선", "image_url", "data:image/png;base64,AAAA"} {
		if !strings.Contains(content, want) {
			t.Errorf("the request is missing %q: %s", want, content)
		}
	}
	if _, _, err := RunAiWritingAssist(context.Background(), OpenAIClientConfig{BaseURL: server.URL}, "m", models.AiAssistRequest{Action: models.AI_ACTION_DEAL, Deal: &models.AiDealInput{}}); err == nil {
		t.Fatal("an empty request was sent")
	}
}

func TestVisiblePageTextSkipsMenusAndScripts(t *testing.T) {
	long := strings.Repeat("제품 설명입니다. ", 40)
	got := visiblePageText([]byte("<body><header>메뉴</header><nav>링크</nav><main><h1>제품</h1><script>x()</script><p>"+long+"</p></main><footer>약관</footer></body>"), 100)
	if !strings.HasPrefix(got, "제품\n제품 설명입니다.") || strings.Contains(got, "메뉴") || strings.Contains(got, "x()") || len([]rune(got)) != 100 {
		t.Fatalf("text = %q", got)
	}
}
