// 상품 링크의 추적용 값과 제휴 표시를 다룬다. 설정이나 DB에 의존하지 않아 설치 과정에서도 쓸 수 있다.
package linkurl

import (
	"crypto/sha1"
	"encoding/hex"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

var (
	amazonHostPattern = regexp.MustCompile(`(^|\.)amazon\.[a-z]{2,3}(\.[a-z]{2})?$`)
	amazonRefPattern  = regexp.MustCompile(`/ref=[^/]*$`)
	// 판매처가 상품마다 붙이는 번호. 옵션이나 유입 경로가 달라도 같은 상품으로 본다.
	aliProductPattern     = regexp.MustCompile(`/(?:item|i)/(\d+)`)
	coupangProductPattern = regexp.MustCompile(`/products/(\d+)`)
	amazonProductPattern  = regexp.MustCompile(`/(?:dp|gp/product)/([A-Za-z0-9]{10})`)
	hostPrefixPattern     = regexp.MustCompile(`^(www|m|mobile)\.`)

	// 광고 클릭이나 공유한 사람을 구별하는 값. 어떤 링크에서도 상품을 여는 데 필요하지 않다.
	clickParams = []string{"srsltid", "gclid", "gclsrc", "dclid", "gbraid", "wbraid", "fbclid", "msclkid", "ttclid", "twclid", "yclid",
		"igshid", "igsh", "mc_cid", "mc_eid", "_ga", "_gl", "_hsenc", "_hsmi", "mkt_tok"}
	// 유입 경로를 기록하는 값. 제휴 링크에서는 실적 확인에 쓰일 수 있어 남긴다.
	visitParams = []string{"spm", "scm", "spm_id_from", "napm", "n_media", "n_query", "n_rank", "n_ad_group", "n_ad", "n_ad_group_type",
		"n_match", "n_network", "n_campaign_type", "n_keyword", "n_keyword_id", "n_mall_id", "n_mall_pid"}
)

// HostIs는 주소가 지정한 도메인이나 그 하위 도메인인지 확인한다.
func HostIs(host string, domains ...string) bool {
	return slices.ContainsFunc(domains, func(domain string) bool { return host == domain || strings.HasSuffix(host, "."+domain) })
}

// 상품을 고르는 데 필요한 값만 남겨도 되는 판매처의 상품 페이지인지 확인한다.
func productPageParams(host string, path string) ([]string, bool) {
	switch {
	case HostIs(host, "aliexpress.com", "aliexpress.us") && (strings.HasPrefix(path, "/item/") || strings.HasPrefix(path, "/i/")):
		return []string{"sku_id", "skuid"}, true
	case HostIs(host, "coupang.com") && strings.Contains(path, "/products/"):
		return []string{"itemid", "vendoritemid"}, true
	case amazonHostPattern.MatchString(host) && (strings.Contains(path, "/dp/") || strings.Contains(path, "/gp/product/")):
		return []string{"th", "psc", "smid"}, true
	}
	return nil, false
}

// IsAffiliate은 널리 쓰이는 제휴 링크인지 판단한다. 확실한 표시만 보므로 false가 제휴가 아니라는 뜻은 아니다.
func IsAffiliate(raw string) bool {
	parsed, err := url.Parse(raw)
	return err == nil && isAffiliate(parsed)
}

func isAffiliate(parsed *url.URL) bool {
	host := strings.ToLower(parsed.Hostname())
	if HostIs(host, "s.click.aliexpress.com", "link.coupang.com", "linkprice.com") {
		return true
	}
	keys := []string{"aff_id", "affiliate_id"}
	switch {
	case HostIs(host, "aliexpress.com", "aliexpress.us"):
		keys = append(keys, "aff_trace_key", "aff_fcid", "aff_fsk", "aff_short_key", "aff_platform")
	case HostIs(host, "coupang.com"):
		keys = append(keys, "lptag")
	case amazonHostPattern.MatchString(host):
		keys = append(keys, "tag")
	}
	query := parsed.Query()
	return slices.ContainsFunc(keys, func(key string) bool { return query.Get(key) != "" })
}

// Clean은 상품을 여는 데 필요 없는 추적용 값을 지운다. 제휴 링크는 실적 확인에 필요한 값을 남기고
// 클릭 구별 값만 지운다. 작성자가 제휴 링크라고 표시했다면 affiliate를 true로 넘긴다.
// 남는 값의 순서와 표기는 바꾸지 않는다.
func Clean(raw string, affiliate bool) string {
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

func productKey(host string, path string) string {
	var match []string
	switch {
	case HostIs(host, "aliexpress.com", "aliexpress.us"):
		host, match = "aliexpress", aliProductPattern.FindStringSubmatch(path)
	case HostIs(host, "coupang.com"):
		host, match = "coupang", coupangProductPattern.FindStringSubmatch(path)
	case amazonHostPattern.MatchString(host):
		match = amazonProductPattern.FindStringSubmatch(path)
	}
	if len(match) < 2 {
		return ""
	}
	return host + "/" + strings.ToUpper(match[1])
}

// Key는 같은 상품을 가리키는 주소가 같은 값이 되도록 줄인 뒤 짧은 고정 길이로 만든다.
// 짧은 공유 주소는 열어 보기 전에는 어떤 상품인지 알 수 없으므로 주소가 같을 때만 같은 값이 된다.
func Key(raw string) string {
	parsed, err := url.Parse(Clean(raw, false))
	if err != nil || parsed.Host == "" {
		return ""
	}
	host := hostPrefixPattern.ReplaceAllString(strings.ToLower(parsed.Hostname()), "")
	key := productKey(host, parsed.Path)
	if key == "" {
		// 값의 순서만 다른 주소도 같은 주소로 본다.
		key = host + strings.TrimRight(parsed.EscapedPath(), "/") + "?" + parsed.Query().Encode()
	}
	digest := sha1.Sum([]byte(key))
	return hex.EncodeToString(digest[:])
}
