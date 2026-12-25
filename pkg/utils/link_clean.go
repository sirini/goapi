package utils

import (
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/sirini/goapi/pkg/models"
)

var (
	amazonHostPattern = regexp.MustCompile(`(^|\.)amazon\.[a-z]{2,3}(\.[a-z]{2})?$`)
	amazonRefPattern  = regexp.MustCompile(`/ref=[^/]*$`)

	// 광고 클릭이나 공유한 사람을 구별하는 값. 어떤 링크에서도 상품을 여는 데 필요하지 않다.
	clickParams = []string{"srsltid", "gclid", "gclsrc", "dclid", "gbraid", "wbraid", "fbclid", "msclkid", "ttclid", "twclid", "yclid",
		"igshid", "igsh", "mc_cid", "mc_eid", "_ga", "_gl", "_hsenc", "_hsmi", "mkt_tok"}
	// 유입 경로를 기록하는 값. 제휴 링크에서는 실적 확인에 쓰일 수 있어 남긴다.
	visitParams = []string{"spm", "scm", "spm_id_from", "napm", "n_media", "n_query", "n_rank", "n_ad_group", "n_ad", "n_ad_group_type",
		"n_match", "n_network", "n_campaign_type", "n_keyword", "n_keyword_id", "n_mall_id", "n_mall_pid"}
)

func hostIs(host string, domains ...string) bool {
	return slices.ContainsFunc(domains, func(domain string) bool { return host == domain || strings.HasSuffix(host, "."+domain) })
}

// 상품을 고르는 데 필요한 값만 남겨도 되는 판매처의 상품 페이지인지 확인한다.
func productPageParams(host string, path string) ([]string, bool) {
	switch {
	case hostIs(host, "aliexpress.com", "aliexpress.us") && (strings.HasPrefix(path, "/item/") || strings.HasPrefix(path, "/i/")):
		return []string{"sku_id", "skuid"}, true
	case hostIs(host, "coupang.com") && strings.Contains(path, "/products/"):
		return []string{"itemid", "vendoritemid"}, true
	case amazonHostPattern.MatchString(host) && (strings.Contains(path, "/dp/") || strings.Contains(path, "/gp/product/")):
		return []string{"th", "psc", "smid"}, true
	}
	return nil, false
}

// IsAffiliateURL은 널리 쓰이는 제휴 링크인지 판단한다. 확실한 표시만 보므로 false가 제휴가 아니라는 뜻은 아니다.
func IsAffiliateURL(raw string) bool {
	parsed, err := url.Parse(raw)
	return err == nil && isAffiliate(parsed)
}

func isAffiliate(parsed *url.URL) bool {
	host := strings.ToLower(parsed.Hostname())
	if hostIs(host, "s.click.aliexpress.com", "link.coupang.com", "linkprice.com") {
		return true
	}
	keys := []string{"aff_id", "affiliate_id"}
	switch {
	case hostIs(host, "aliexpress.com", "aliexpress.us"):
		keys = append(keys, "aff_trace_key", "aff_fcid", "aff_fsk", "aff_short_key", "aff_platform")
	case hostIs(host, "coupang.com"):
		keys = append(keys, "lptag")
	case amazonHostPattern.MatchString(host):
		keys = append(keys, "tag")
	}
	query := parsed.Query()
	return slices.ContainsFunc(keys, func(key string) bool { return query.Get(key) != "" })
}

// CleanSharedURL은 상품을 여는 데 필요 없는 추적용 값을 지운다. 제휴 링크는 실적 확인에 필요한 값을 남기고
// 클릭 구별 값만 지운다. 작성자가 제휴 링크라고 표시했다면 affiliate를 true로 넘긴다.
// 남는 값의 순서와 표기는 바꾸지 않는다.
func CleanSharedURL(raw string, affiliate bool) string {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return raw
	}
	affiliate = affiliate || isAffiliate(parsed)
	host := strings.ToLower(parsed.Hostname())
	allowed, productPage := productPageParams(host, parsed.Path)
	if productPage && !affiliate && amazonHostPattern.MatchString(host) && parsed.RawPath == "" {
		parsed.Path = amazonRefPattern.ReplaceAllString(parsed.Path, "")
	}
	kept := make([]string, 0)
	for _, pair := range strings.Split(parsed.RawQuery, "&") {
		if pair == "" {
			continue
		}
		key, _, _ := strings.Cut(pair, "=")
		if decoded, err := url.QueryUnescape(key); err == nil {
			key = decoded
		}
		key = strings.ToLower(key)
		remove := slices.Contains(clickParams, key)
		if !affiliate {
			remove = remove || strings.HasPrefix(key, "utm_") || slices.Contains(visitParams, key) ||
				productPage && !slices.Contains(allowed, key)
		}
		if !remove {
			kept = append(kept, pair)
		}
	}
	parsed.RawQuery = strings.Join(kept, "&")
	parsed.ForceQuery = false
	return parsed.String()
}

// 알리익스프레스 상품 페이지는 가격을 스크립트로 채워 서버에서 읽을 수 없다. 대신 목록에서 상품을 눌렀을 때
// 주소에 붙는 pdp_npi에 회원이 본 정가와 판매가가 있다. 예: 6@dis!KRW!748703!374400!...
func readLinkPrice(raw string, result *models.LinkPreview) {
	parsed, err := url.Parse(raw)
	if err != nil || !hostIs(strings.ToLower(parsed.Hostname()), "aliexpress.com", "aliexpress.us") {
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
