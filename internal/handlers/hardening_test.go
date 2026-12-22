package handlers

import (
	"encoding/xml"
	"testing"
)

func TestRssTextCannotBreakOutOfAnElement(t *testing.T) {
	raw := `</title><item><title>injected & <b>bold</b>`
	var decoded struct {
		Text string `xml:",chardata"`
	}
	if err := xml.Unmarshal([]byte("<title>"+rssText(raw)+"</title>"), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Text != raw {
		t.Fatalf("decoded title = %q", decoded.Text)
	}
}

func TestOAuthRegistrationRequiresEmail(t *testing.T) {
	handler := &NuboOAuth2Handler{}
	for _, email := range []string{"", "  ", "not-an-email"} {
		if uid := handler.UtilRegisterUser(email, "name", ""); uid != 0 {
			t.Fatalf("UtilRegisterUser(%q) = %d", email, uid)
		}
	}
}

func TestOAuthDisplayNameIsEscapedAndFitsColumn(t *testing.T) {
	if got := oauthDisplayName("<b>홍길동</b>"); got != "&lt;b&gt;홍길동&lt;/b&gt;" {
		t.Fatalf("name = %q", got)
	}
	if got := oauthDisplayName("<<<<<<<<<<<<<<<<<<<<"); len([]rune(got)) > 30 || got == "" {
		t.Fatalf("name = %q", got)
	}
}
