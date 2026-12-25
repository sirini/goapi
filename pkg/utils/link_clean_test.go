package utils

import (
	"testing"

	"github.com/sirini/goapi/pkg/models"
)

const aliLink = "https://ko.aliexpress.com/item/1005012352909561.html?algo_pvid=973c&pdp_ext_f=%7B%22order%22%3A%22-1%22%7D&pdp_npi=6%40dis%21KRW%21748703%21374400%21%21%213638.67%211819.57%21%402102eb&curPageLogUid=Jk&utparam-url=scene%3Asearch"

func TestCleanSharedURLKeepsWhatOpensTheProduct(t *testing.T) {
	for raw, want := range map[string]string{
		aliLink: "https://ko.aliexpress.com/item/1005012352909561.html",
		"https://ko.aliexpress.com/item/1.html?sku_id=12&spm=a2g":                                            "https://ko.aliexpress.com/item/1.html?sku_id=12",
		"https://www.melgeek.com/ko-kr/blogs/a?srsltid=AY6E&variant=3":                                       "https://www.melgeek.com/ko-kr/blogs/a?variant=3",
		"https://www.coupang.com/vp/products/1?itemId=2&vendorItemId=3&q=a&searchId=b":                       "https://www.coupang.com/vp/products/1?itemId=2&vendorItemId=3",
		"https://www.amazon.co.jp/Name/dp/B0/ref=sr_1_1?crid=1&th=1":                                         "https://www.amazon.co.jp/Name/dp/B0?th=1",
		"https://shop.example/goods?no=5&utm_source=x&UTM_Medium=y&NaPm=ct&opt=%ED%95%9C&flag#detail":        "https://shop.example/goods?no=5&opt=%ED%95%9C&flag#detail",
		"https://shop.example/goods?b=2&a=1":                                                                 "https://shop.example/goods?b=2&a=1",
		"https://shop.example/goods?utm_source=x":                                                            "https://shop.example/goods",
		"https://notaliexpress.com/item/1.html?pdp_npi=1":                                                    "https://notaliexpress.com/item/1.html?pdp_npi=1",
		"https://s.click.aliexpress.com/e/_abc?bz=300":                                                       "https://s.click.aliexpress.com/e/_abc?bz=300",
		"https://ko.aliexpress.com/item/1.html?aff_fcid=9&aff_platform=portals&sk=_a&utm_source=p&fbclid=zz": "https://ko.aliexpress.com/item/1.html?aff_fcid=9&aff_platform=portals&sk=_a&utm_source=p",
		"https://www.amazon.com/dp/B0/ref=x?tag=me-20&linkCode=ll1&gclid=1":                                  "https://www.amazon.com/dp/B0/ref=x?tag=me-20&linkCode=ll1",
	} {
		if got := CleanSharedURL(raw, false); got != want {
			t.Errorf("CleanSharedURL(%q)\n got %q\nwant %q", raw, got, want)
		}
		if again := CleanSharedURL(want, false); again != want {
			t.Errorf("cleaning twice changed %q to %q", want, again)
		}
	}
}

// 알려지지 않은 제휴 방식이라도 작성자가 표시했다면 실적에 쓰일 수 있는 값을 남긴다.
func TestCleanSharedURLTrustsTheAuthorsAffiliateMark(t *testing.T) {
	raw := "https://ko.aliexpress.com/item/1.html?partner=me&utm_source=me&fbclid=1"
	if got := CleanSharedURL(raw, true); got != "https://ko.aliexpress.com/item/1.html?partner=me&utm_source=me" {
		t.Fatalf("got %q", got)
	}
}

func TestIsAffiliateURL(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://s.click.aliexpress.com/e/_a": true, "https://link.coupang.com/a/b": true, "https://www.amazon.com/dp/B0?tag=me-20": true,
		"https://ko.aliexpress.com/item/1.html?aff_fcid=1": true, "https://ko.aliexpress.com/item/1.html?aff_platform=&sk=": false,
		"https://blog.example/post?tag=news": false, aliLink: false,
	} {
		if got := IsAffiliateURL(raw); got != want {
			t.Errorf("IsAffiliateURL(%q) = %v", raw, got)
		}
	}
}

func TestReadLinkPrice(t *testing.T) {
	result := models.LinkPreview{}
	readLinkPrice(aliLink, &result)
	if result.Price != 374400 || result.OriginalPrice != 748703 || result.Currency != "KRW" {
		t.Fatalf("price in the link = %+v", result)
	}
	for _, raw := range []string{
		"https://shop.example/item/1.html?pdp_npi=6%40dis%21KRW%21748703%21374400", "https://ko.aliexpress.com/item/1.html?pdp_npi=6%40dis%21KRW",
		"https://ko.aliexpress.com/item/1.html?pdp_npi=6%40dis%21won%211%212", "https://ko.aliexpress.com/item/1.html?pdp_npi=6%40dis%21KRW%21NaN%21NaN",
	} {
		result = models.LinkPreview{}
		if readLinkPrice(raw, &result); result.Price != 0 || result.OriginalPrice != 0 {
			t.Errorf("unexpected price from %q: %+v", raw, result)
		}
	}
}
