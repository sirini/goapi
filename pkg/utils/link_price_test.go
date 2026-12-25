package utils

import (
	"testing"

	"github.com/sirini/goapi/pkg/models"
)

const aliLink = "https://ko.aliexpress.com/item/1005012352909561.html?algo_pvid=973c&pdp_ext_f=%7B%22order%22%3A%22-1%22%7D&pdp_npi=6%40dis%21KRW%21748703%21374400%21%21%213638.67%211819.57%21%402102eb&curPageLogUid=Jk&utparam-url=scene%3Asearch"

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
