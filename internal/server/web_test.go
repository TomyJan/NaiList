package server

import (
	"encoding/xml"
	"html"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestStartupWebInjection(t *testing.T) {
	cfg := Config{PublicURL: "https://site.example", Version: "0.1.1-abcdef0", Commit: "abcdef0123456789abcdef0123456789abcdef01", UmamiScriptURL: "https://stats.example.com/script.js?x=1&y=2", UmamiWebsiteID: "00000000-0000-0000-0000-000000000001"}
	handler := New(cfg, nil, &memoryGroups{}).Routes()
	// Runtime configuration is captured at construction, not read on each request.
	t.Setenv("UMAMI_SCRIPT_URL", "https://changed.example.com/script.js")
	for _, route := range []string{"/", "/terms", "/privacy", "/manage", "/admin", "/admin/", "/admin/users", "/admin/groups", "/admin/sites", "/index.html"} {
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, httptest.NewRequest("GET", route, nil))
		body := out.Body.String()
		if !strings.Contains(body, `name="nailist-commit" content="abcdef0123456789abcdef0123456789abcdef01"`) {
			t.Fatalf("%s: full build commit missing from page", route)
		}
		if out.Code != 200 || !strings.Contains(body, `name="nailist-version" content="0.1.1-abcdef0"`) || !strings.Contains(body, `src="`+html.EscapeString(cfg.UmamiScriptURL)+`"`) || !strings.Contains(body, `data-website-id="`+cfg.UmamiWebsiteID+`"`) || strings.Contains(body, "__NAILIST_RUNTIME__") || strings.Contains(body, "__NAILIST_PAGE_META__") || strings.Contains(body, "changed.example.com") {
			t.Fatalf("%s: %d %s", route, out.Code, body)
		}
		if (route == "/manage" || strings.HasPrefix(route, "/admin")) && (out.Header().Get("X-Robots-Tag") != "noindex, nofollow" || strings.Contains(body, `rel="canonical"`)) {
			t.Fatalf("%s: private page exposed indexable metadata", route)
		}
		if (route == "/" || route == "/index.html" || route == "/terms" || route == "/privacy") && (out.Header().Get("X-Robots-Tag") != "index, follow" || !strings.Contains(body, `rel="canonical" href="https://site.example`)) {
			t.Fatalf("%s: public canonical metadata missing: %s", route, body)
		}
		csp := out.Header().Get("Content-Security-Policy")
		if strings.Contains(csp, "'unsafe-eval'") || strings.Contains(csp, "'unsafe-inline'") {
			t.Fatalf("WASM support must not enable inline scripts or JavaScript eval: %s", csp)
		}
		for _, directive := range []string{"script-src 'self' 'wasm-unsafe-eval' https://stats.example.com", "connect-src 'self' https://stats.example.com", "style-src 'self' https://cdn.amoe.cc", "font-src 'self' https://cdn-file.hyperos.mi.com", "img-src 'self' https: data: blob:"} {
			if !strings.Contains(csp, directive) {
				t.Fatalf("missing CSP directive %s: %s", directive, csp)
			}
		}
		for _, directive := range []string{"https://cdn.amoe.cc/web-static/private/tomyjan-website/nailong/audio/", "media-src 'self' blob: https://cdn.amoe.cc/web-static/private/tomyjan-website/nailong/audio/"} {
			if !strings.Contains(csp, directive) {
				t.Fatalf("missing audio CSP permission %s: %s", directive, csp)
			}
		}
		if out.Header().Get("Cache-Control") != "no-cache" {
			t.Fatal("HTML must revalidate after restart")
		}
	}
	plain := httptest.NewRecorder()
	New(Config{Version: "0.1.1"}, nil, &memoryGroups{}).Routes().ServeHTTP(plain, httptest.NewRequest("GET", "/", nil))
	if strings.Contains(plain.Body.String(), "data-website-id") || strings.Contains(plain.Header().Get("Content-Security-Policy"), "stats.example.com") {
		t.Fatal("disabled analytics must not inject a script or origin")
	}
}

func TestInvalidUmamiConfig(t *testing.T) {
	for _, cfg := range []Config{
		{UmamiScriptURL: "https://stats.example/script.js"},
		{UmamiWebsiteID: "abc"},
		{UmamiScriptURL: "javascript:alert(1)", UmamiWebsiteID: "abc"},
		{UmamiScriptURL: "https://user:pass@stats.example/script.js", UmamiWebsiteID: "abc"},
		{UmamiScriptURL: "https://stats.example;evil/script.js", UmamiWebsiteID: "abc"},
		{UmamiScriptURL: "https://stats.example/script.js", UmamiWebsiteID: `abc" onload="alert(1)`},
	} {
		if ValidateWebConfig(cfg) == nil {
			t.Fatalf("invalid config accepted: %+v", cfg)
		}
	}
	if err := ValidateWebConfig(Config{}); err != nil {
		t.Fatal(err)
	}
}

func TestEmbeddedWebWithoutExternalFiles(t *testing.T) {
	t.Chdir(t.TempDir())
	handler := New(Config{}, nil, &memoryGroups{}).Routes()
	var index string
	for _, route := range []string{"/", "/terms", "/privacy", "/manage"} {
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, httptest.NewRequest(http.MethodGet, route, nil))
		if out.Code != http.StatusOK || !strings.Contains(out.Body.String(), `<div id="root"></div>`) {
			t.Fatalf("%s: %d %s", route, out.Code, out.Body.String())
		}
		index = out.Body.String()
	}
	assets := regexp.MustCompile(`(?:src|href)="(/[^"?]+\.(?:js|css|ico|png))"`).FindAllStringSubmatch(index, -1)
	if len(assets) < 3 {
		t.Fatal("built frontend must include scripts, styles and an icon")
	}
	for _, asset := range assets {
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, httptest.NewRequest(http.MethodGet, asset[1], nil))
		if out.Code != http.StatusOK || out.Body.Len() == 0 || strings.HasPrefix(out.Header().Get("Content-Type"), "text/html") {
			t.Fatalf("asset %s: %d %s", asset[1], out.Code, out.Header().Get("Content-Type"))
		}
		if out.Header().Get("X-Robots-Tag") != "noindex, nofollow" {
			t.Errorf("asset %s: X-Robots-Tag=%q", asset[1], out.Header().Get("X-Robots-Tag"))
		}
	}
	for _, route := range []string{"/unknown", "/assets/missing.js", "/assets/", "/api/unknown", "/../../go.mod"} {
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, httptest.NewRequest(http.MethodGet, route, nil))
		if out.Code != http.StatusNotFound {
			t.Fatalf("%s: expected 404, got %d", route, out.Code)
		}
		if out.Header().Get("X-Robots-Tag") != "noindex, nofollow" {
			t.Errorf("%s: X-Robots-Tag=%q", route, out.Header().Get("X-Robots-Tag"))
		}
	}
}

func TestSearchDiscoveryFiles(t *testing.T) {
	baseURL := "https://nai.amoe.cc"
	handler := New(Config{PublicURL: baseURL}, nil, &memoryGroups{}).Routes()
	for _, test := range []struct {
		path, contentType, contains string
	}{
		{"/robots.txt", "text/plain; charset=utf-8", "Sitemap: https://nai.amoe.cc/sitemap.xml"},
		{"/sitemap.xml", "application/xml; charset=utf-8", "https://nai.amoe.cc/terms"},
		{"/llms.txt", "text/markdown; charset=utf-8", "[隐私政策](https://nai.amoe.cc/privacy)"},
	} {
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, httptest.NewRequest(http.MethodGet, test.path, nil))
		if out.Code != http.StatusOK || out.Header().Get("Content-Type") != test.contentType || !strings.Contains(out.Body.String(), test.contains) || strings.Contains(out.Body.String(), "{{PUBLIC_URL}}") {
			t.Fatalf("%s: status=%d content-type=%q body=%q", test.path, out.Code, out.Header().Get("Content-Type"), out.Body.String())
		}
	}
	for _, test := range []struct {
		path, canonical, title, robots string
	}{
		{"/", baseURL + "/", "奶群列表 - NaiList", "index, follow"},
		{"/terms", baseURL + "/terms", "用户协议 - NaiList", "index, follow"},
		{"/privacy", baseURL + "/privacy", "隐私政策 - NaiList", "index, follow"},
		{"/manage", "", "管理奶表 - NaiList", "noindex, nofollow"},
		{"/admin", "", "站点概览 - NaiList", "noindex, nofollow"},
	} {
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, httptest.NewRequest(http.MethodGet, test.path, nil))
		body := out.Body.String()
		if out.Code != http.StatusOK || !strings.Contains(body, "<title>"+test.title+"</title>") || !strings.Contains(body, `content="`+test.robots+`"`) {
			t.Fatalf("%s: status=%d missing title or robots metadata: %s", test.path, out.Code, body)
		}
		if test.canonical != "" && !strings.Contains(body, `rel="canonical" href="`+test.canonical+`"`) {
			t.Fatalf("%s: canonical URL missing: %s", test.path, body)
		}
		if test.canonical == "" && strings.Contains(body, `rel="canonical"`) {
			t.Fatalf("%s: private page should not advertise a canonical URL", test.path)
		}
		if out.Header().Get("X-Robots-Tag") != test.robots {
			t.Fatalf("%s: X-Robots-Tag=%q", test.path, out.Header().Get("X-Robots-Tag"))
		}
	}
	robots := httptest.NewRecorder()
	handler.ServeHTTP(robots, httptest.NewRequest(http.MethodGet, "/robots.txt", nil))
	for _, rule := range []string{
		"User-agent: Googlebot\nAllow: /",
		"User-agent: OAI-SearchBot\nAllow: /",
		"User-agent: Claude-SearchBot\nAllow: /",
		"User-agent: GPTBot\nDisallow: /",
		"User-agent: Google-Extended\nDisallow: /",
		"User-agent: ClaudeBot\nDisallow: /",
		"User-agent: ChatGPT-User\nAllow: /",
	} {
		if !strings.Contains(robots.Body.String(), rule) {
			t.Errorf("robots.txt missing crawler policy %q", rule)
		}
	}
	var sitemap struct {
		XMLName xml.Name `xml:"urlset"`
		URLs    []struct {
			Loc string `xml:"loc"`
		} `xml:"url"`
	}
	sitemapResponse := httptest.NewRecorder()
	handler.ServeHTTP(sitemapResponse, httptest.NewRequest(http.MethodGet, "/sitemap.xml", nil))
	if err := xml.Unmarshal(sitemapResponse.Body.Bytes(), &sitemap); err != nil || sitemap.XMLName.Local != "urlset" {
		t.Fatalf("invalid sitemap XML: %v", err)
	}
	wantURLs := []string{baseURL + "/", baseURL + "/terms", baseURL + "/privacy"}
	if len(sitemap.URLs) != len(wantURLs) {
		t.Fatalf("unexpected sitemap URL count: %+v", sitemap.URLs)
	}
	for i, want := range wantURLs {
		if sitemap.URLs[i].Loc != want {
			t.Errorf("sitemap URL %d = %q; want %q", i, sitemap.URLs[i].Loc, want)
		}
	}
	llms := httptest.NewRecorder()
	handler.ServeHTTP(llms, httptest.NewRequest(http.MethodGet, "/llms.txt", nil))
	if !strings.HasPrefix(llms.Body.String(), "# NaiList\n") || !strings.Contains(llms.Body.String(), "由用户提交") || !strings.Contains(llms.Body.String(), "Base URL: https://nai.amoe.cc/") {
		t.Fatalf("llms.txt missing accurate site context: %s", llms.Body.String())
	}
	for _, route := range []string{"/api/groups"} {
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, httptest.NewRequest(http.MethodGet, route, nil))
		if out.Code != http.StatusOK || out.Header().Get("X-Robots-Tag") != "noindex, nofollow" || !strings.HasPrefix(out.Header().Get("Content-Type"), "application/json") {
			t.Fatalf("%s: status=%d content-type=%q x-robots-tag=%q", route, out.Code, out.Header().Get("Content-Type"), out.Header().Get("X-Robots-Tag"))
		}
	}
}

func TestSearchDiscoveryFilesRequireConfiguredPublicURL(t *testing.T) {
	for _, route := range []string{"/robots.txt", "/sitemap.xml", "/llms.txt"} {
		out := httptest.NewRecorder()
		New(Config{}, nil, &memoryGroups{}).Routes().ServeHTTP(out, httptest.NewRequest(http.MethodGet, route, nil))
		if out.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s without PUBLIC_URL: status=%d", route, out.Code)
		}
	}
}
