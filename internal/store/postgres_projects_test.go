package store

import "testing"

func TestSanitizeProjectLinkURLRequiresHostForHTTPURLs(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "https absolute", raw: "https://example.com/path?q=1", want: "https://example.com/path?q=1"},
		{name: "http absolute", raw: "http://example.com", want: "http://example.com"},
		{name: "root relative", raw: "/projects/example", want: "/projects/example"},
		{name: "fragment", raw: "#details", want: "#details"},
		{name: "query", raw: "?tab=links", want: "?tab=links"},
		{name: "mailto", raw: "mailto:hello@example.com", want: "mailto:hello@example.com"},
		{name: "tel", raw: "tel:+821012345678", want: "tel:+821012345678"},
		{name: "protocol relative", raw: "//example.com/path", want: ""},
		{name: "https without host", raw: "https:example.com", want: ""},
		{name: "http slash without host", raw: "http:/example.com", want: ""},
		{name: "javascript", raw: "javascript:alert(1)", want: ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := sanitizeProjectLinkURL(tc.raw); got != tc.want {
				t.Fatalf("sanitizeProjectLinkURL(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}
