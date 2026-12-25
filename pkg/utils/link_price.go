package utils

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/sirini/goapi/pkg/linkurl"
	"github.com/sirini/goapi/pkg/models"
)

// 알리익스프레스 상품 페이지는 가격을 스크립트로 채워 서버에서 읽을 수 없다. 대신 목록에서 상품을 눌렀을 때
// 주소에 붙는 pdp_npi에 회원이 본 정가와 판매가가 있다. 예: 6@dis!KRW!748703!374400!...
func readLinkPrice(raw string, result *models.LinkPreview) {
	parsed, err := url.Parse(raw)
	if err != nil || !linkurl.HostIs(strings.ToLower(parsed.Hostname()), "aliexpress.com", "aliexpress.us") {
		return
	}
	fields := strings.Split(parsed.Query().Get("pdp_npi"), "!")
	if len(fields) < 4 || !strings.HasSuffix(fields[0], "@dis") || !currencyPattern.MatchString(fields[1]) {
		return
	}
	original, _ := strconv.ParseFloat(fields[2], 64)
	price, _ := strconv.ParseFloat(fields[3], 64)
	if price <= 0 {
		price, original = original, 0
	}
	if !(price > 0) || price > models.MaxDealPrice || !(original >= 0) || original > models.MaxDealPrice {
		return
	}
	result.Price, result.Currency, result.OriginalPrice = price, fields[1], 0
	if original > price {
		result.OriginalPrice = original
	}
}
