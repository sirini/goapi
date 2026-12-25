package utils

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/pkg/models"
)

func TestCheckDealParamsStoresCleanLinks(t *testing.T) {
	read := func(form url.Values) (*models.DealInfo, error) {
		var deal *models.DealInfo
		var err error
		app := fiber.New()
		app.Post("/", func(c fiber.Ctx) error {
			deal, err = checkDealParams(c, form)
			return nil
		})
		request := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(form.Encode()))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if _, testErr := app.Test(request); testErr != nil {
			t.Fatal(testErr)
		}
		return deal, err
	}
	// 지우기 전에는 길이 제한을 넘는 광고 주소도 받는다.
	deal, err := read(url.Values{"dealUrl": {aliLink + "&x=" + strings.Repeat("a", 2500)}, "dealPrice": {"374400"},
		"dealOfficialUrl": {"https://maker.example/one?srsltid=1&v=2"}})
	if err != nil || deal.Url != "https://ko.aliexpress.com/item/1005012352909561.html" || deal.OfficialUrl != "https://maker.example/one?v=2" {
		t.Fatalf("deal = %+v, %v", deal, err)
	}
	deal, err = read(url.Values{"dealUrl": {"https://shop.example/1?utm_source=me&fbclid=2"}, "dealPrice": {"1"}, "dealAffiliate": {"true"}})
	if err != nil || deal.Url != "https://shop.example/1?utm_source=me" || !deal.Affiliate {
		t.Fatalf("affiliate deal = %+v, %v", deal, err)
	}
	if _, err = read(url.Values{"dealUrl": {"https://shop.example/1?a=" + strings.Repeat("a", 2500)}, "dealPrice": {"1"}}); err == nil {
		t.Fatal("an address that is still too long was accepted")
	}
}
