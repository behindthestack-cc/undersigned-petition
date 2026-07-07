package web

import "testing"

func TestSplitLocalePrefix(t *testing.T) {
	cases := []struct {
		path     string
		wantCode string
		wantRest string
	}{
		{"/en/", "en", "/"},
		{"/en", "en", "/"},
		{"/en/news", "en", "/news"},
		{"/en/news/my-slug", "en", "/news/my-slug"},
		{"/xx/news", "xx", "/news"},
	}
	for _, c := range cases {
		code, rest := splitLocalePrefix(c.path)
		if code != c.wantCode || rest != c.wantRest {
			t.Errorf("splitLocalePrefix(%q) = (%q, %q), want (%q, %q)", c.path, code, rest, c.wantCode, c.wantRest)
		}
	}
}

func TestIsUnprefixedPath(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{"/static/css/app.css", true},
		{"/uploads/1.png", true},
		{"/robots.txt", true},
		{"/sitemap.xml", true},
		{"/admin", true},
		{"/admin/", true},
		{"/admin/signatures", true},
		{"/", false},
		{"/en/", false},
		{"/news", false},
		{"/xx/news", false},
	}
	for _, c := range cases {
		if got := isUnprefixedPath(c.path); got != c.want {
			t.Errorf("isUnprefixedPath(%q) = %v, want %v", c.path, got, c.want)
		}
	}
}
