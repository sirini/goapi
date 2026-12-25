package utils

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"

	"github.com/sirini/goapi/pkg/models"
)

func TestLinkPreviewNeverConnectsToPrivateNetworks(t *testing.T) {
	for _, address := range []string{
		"127.0.0.1", "10.0.0.1", "172.16.5.4", "192.168.0.1", "169.254.169.254", "100.64.0.1", "0.0.0.0", "224.0.0.1",
		"255.255.255.255", "198.18.0.1", "::1", "::", "fe80::1", "fc00::1", "ff02::1", "::ffff:127.0.0.1", "::ffff:10.0.0.1",
		"64:ff9b::7f00:1", "2002:7f00:1::", "::7f00:1",
	} {
		if isPublicAddress(netip.MustParseAddr(address)) {
			t.Errorf("%s was treated as public", address)
		}
	}
	for _, address := range []string{"8.8.8.8", "2606:4700:4700::1111", "::ffff:8.8.8.8"} {
		if !isPublicAddress(netip.MustParseAddr(address)) {
			t.Errorf("%s was blocked", address)
		}
	}
	if guardPreviewDial("tcp", "8.8.8.8:3306", nil) == nil {
		t.Error("an unexpected port was allowed")
	}

	called := false
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	defer server.Close()
	local := strings.Replace(server.URL, "127.0.0.1", "127.0.0.1.nip.invalid", 1)
	for _, target := range []string{server.URL, local, "http://localhost/", "file:///etc/passwd", "gopher://a.b/", "http://user:pw@example.com/", "https://example.com/\nX: y"} {
		if _, err := FetchLinkPreview(context.Background(), target); err == nil {
			t.Errorf("%q was fetched", target)
		}
	}
	if called {
		t.Fatal("the server connected to a private address")
	}
}

func TestLinkPreviewRejectsRedirectToPrivateNetwork(t *testing.T) {
	inside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("redirect reached the private server")
	}))
	defer inside.Close()
	outside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://localhost:"+inside.URL[strings.LastIndex(inside.URL, ":")+1:], http.StatusFound)
	}))
	defer outside.Close()
	if _, err := fetchLinkPreview(context.Background(), newPreviewClient(nil), outside.URL); !errors.Is(err, ErrUnsafeURL) {
		t.Fatalf("redirect result = %v", err)
	}
}

func TestParseLinkPreview(t *testing.T) {
	base, _ := url.Parse("https://shop.example/items/1")
	for name, test := range map[string]struct {
		page string
		want models.LinkPreview
	}{
		"open graph": {
			`<title>ignored</title><meta property="og:title" content="Neo 65 &amp; Kit"><meta property="og:description" content=" a  b ">
			<meta property="og:image" content="/i/1.jpg"><meta property="og:site_name" content="Shop">
			<meta property="product:price:amount" content="129,000"><meta property="product:price:currency" content="krw">`,
			models.LinkPreview{Title: "Neo 65 & Kit", Description: "a b", Image: "https://shop.example/i/1.jpg", SiteName: "Shop", Price: 129000, Currency: "KRW"},
		},
		"structured data": {
			`<title>Page &lt;b&gt;</title><script type="application/ld+json">{"@graph":[{"@type":["Product"],"name":"x","image":["https://cdn.example/a.png"],
			"offers":[{"price":"12.90","priceCurrency":"USD"}]}]}</script>`,
			models.LinkPreview{Title: "Page <b>", Image: "https://cdn.example/a.png", Price: 12.9, Currency: "USD"},
		},
		"insecure image and invalid currency are dropped": {
			`<title>T</title><meta property="og:image" content="http://cdn.example/a.png"><meta property="og:price:amount" content="5"><meta property="og:price:currency" content="<script>">`,
			models.LinkPreview{Title: "T", Price: 5},
		},
	} {
		got := models.LinkPreview{}
		parseLinkPreview(strings.NewReader(test.page), base, &got)
		if got != test.want {
			t.Errorf("%s:\n got %+v\nwant %+v", name, got, test.want)
		}
	}
	for raw, want := range map[string]float64{"₩1,290,000": 1290000, "12,90": 12.9, "1.299,50 €": 1299.5, "US $35.99": 35.99, "free": 0, "99999999999999999": 0} {
		if got := parsePreviewPrice(raw); got != want {
			t.Errorf("price %q = %v, want %v", raw, got, want)
		}
	}
}

func TestNormalizePublicURL(t *testing.T) {
	for _, raw := range []string{"", "javascript:alert(1)", "//example.com", "data:text/html,x", "https://localhost", "https://a.b/" + strings.Repeat("x", 1000), `https://a.b/"onclick`} {
		if value, err := NormalizePublicURL(raw, 1000); err == nil {
			t.Errorf("%q was accepted as %q", raw, value)
		}
	}
	if value, err := NormalizePublicURL(" HTTPS://a.example/한글?q=1 ", 1000); err != nil || !strings.HasPrefix(value, "https://a.example/") {
		t.Errorf("a normal address was rejected: %q, %v", value, err)
	}
}
