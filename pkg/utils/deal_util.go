package utils

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gofiber/fiber/v3"
	"github.com/sirini/goapi/pkg/linkurl"
	"github.com/sirini/goapi/pkg/models"
)

// MaxItemLinks는 글 하나에 연결할 수 있는 아이템의 수다.
const MaxItemLinks = 10

// 판매처 주소와 가격을 검사한다. 구매 정보 항목이 없는 요청이면 nil을 돌려준다.
func checkDealParams(c fiber.Ctx, values map[string][]string) (*models.DealInfo, error) {
	if _, exists := values["dealUrl"]; !exists {
		return nil, nil
	}
	field := func(name string) string { return strings.TrimSpace(c.FormValue(name)) }
	affiliate, _ := strconv.ParseBool(field("dealAffiliate"))
	address, err := checkSharedURL(field("dealUrl"), 2000, affiliate)
	if err != nil {
		return nil, fmt.Errorf("invalid purchase link")
	}
	deal := models.DealInfo{Url: address, Affiliate: affiliate, Currency: strings.ToUpper(field("dealCurrency"))}
	if deal.Currency == "" {
		deal.Currency = "KRW"
	}
	if !currencyPattern.MatchString(deal.Currency) {
		return nil, fmt.Errorf("invalid currency")
	}
	if deal.Price, err = checkDealPrice(field("dealPrice")); err != nil {
		return nil, fmt.Errorf("invalid price")
	}
	if original := field("dealOriginalPrice"); original != "" {
		if deal.OriginalPrice, err = checkDealPrice(original); err != nil {
			return nil, fmt.Errorf("invalid original price")
		}
	}
	if ends := field("dealEnds"); ends != "" {
		if deal.Ends, err = strconv.ParseUint(ends, 10, 63); err != nil {
			return nil, fmt.Errorf("invalid end time")
		}
	}
	for _, text := range []struct {
		name   string
		limit  int
		target *string
	}{
		{"dealShop", 100, &deal.Shop}, {"dealCoupon", 200, &deal.Coupon},
		{"dealPreviewTitle", 300, &deal.PreviewTitle}, {"dealPreviewDescription", 500, &deal.PreviewDescription},
	} {
		*text.target = Escape(field(text.name))
		if utf8.RuneCountInString(*text.target) > text.limit {
			return nil, fmt.Errorf("%s is too long", text.name)
		}
	}
	for _, link := range []struct {
		name   string
		target *string
	}{{"dealOfficialUrl", &deal.OfficialUrl}, {"dealPreviewImage", &deal.PreviewImage}} {
		if raw := field(link.name); raw != "" {
			if *link.target, err = checkSharedURL(raw, maxPublicURLLength, false); err != nil {
				return nil, fmt.Errorf("invalid %s", link.name)
			}
		}
	}
	if deal.PreviewImage != "" && !strings.HasPrefix(deal.PreviewImage, "https://") {
		return nil, fmt.Errorf("invalid dealPreviewImage")
	}
	return &deal, nil
}

// 저장할 주소에서 추적용 값을 지운다. 지우고 나서 길이를 재므로 긴 광고 주소도 받을 수 있다.
func checkSharedURL(raw string, maxLength int, affiliate bool) (string, error) {
	address, err := NormalizePublicURL(raw, 4*maxPublicURLLength)
	if err != nil {
		return "", err
	}
	return NormalizePublicURL(linkurl.Clean(address, affiliate), maxLength)
}

// NormalizeOfficialURL은 공식 페이지 주소를 검사하고 추적용 값을 지운다.
func NormalizeOfficialURL(raw string) (string, error) {
	return checkSharedURL(raw, maxPublicURLLength, false)
}

func checkDealPrice(raw string) (float64, error) {
	price, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(price) || price < 0 || price > models.MaxDealPrice {
		return 0, fmt.Errorf("invalid price")
	}
	return math.Round(price*100) / 100, nil
}

// 연결할 아이템 번호를 읽는다. 항목 자체가 없으면 nil, 비어 있으면 모두 해제한다는 뜻이다.
func checkItemUids(c fiber.Ctx, values map[string][]string) (*[]uint, error) {
	if _, exists := values["itemUids"]; !exists {
		return nil, nil
	}
	uids := make([]uint, 0)
	seen := make(map[uint]struct{})
	for _, raw := range strings.Split(c.FormValue("itemUids"), ",") {
		if raw = strings.TrimSpace(raw); raw == "" {
			continue
		}
		uid, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || uid < 1 {
			return nil, fmt.Errorf("invalid item")
		}
		if _, exists := seen[uint(uid)]; !exists {
			seen[uint(uid)] = struct{}{}
			uids = append(uids, uint(uid))
		}
	}
	if len(uids) > MaxItemLinks {
		return nil, fmt.Errorf("too many items")
	}
	return &uids, nil
}
