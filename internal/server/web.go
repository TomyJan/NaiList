package server

import (
	"bytes"
	"errors"
	"html"
	"io/fs"
	"log/slog"
	"nailist/internal/traffic"
	"nailist/web"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
)

func umamiOrigin(cfg Config) (string, error) {
	if cfg.UmamiScriptURL == "" && cfg.UmamiWebsiteID == "" {
		return "", nil
	}
	u, err := url.ParseRequestURI(cfg.UmamiScriptURL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Fragment != "" || strings.ContainsAny(u.Host, " \t\r\n;,'\"<>\\") || !regexp.MustCompile(`^[A-Za-z0-9_-]+$`).MatchString(cfg.UmamiWebsiteID) {
		return "", errors.New("UMAMI_SCRIPT_URL 和 UMAMI_WEBSITE_ID 须同时配置，脚本地址须为 HTTP(S) URL，网站 ID 只能包含字母、数字、横线和下划线")
	}
	return u.Scheme + "://" + u.Host, nil
}

func ValidateWebConfig(cfg Config) error {
	_, err := umamiOrigin(cfg)
	if err == nil && strings.TrimSpace(cfg.UmamiShareURL) != "" {
		_, err = traffic.New(cfg.UmamiShareURL)
	}
	return err
}

type indexedPage struct {
	path, title, description string
	index                    bool
}

var indexablePages = []indexedPage{
	{path: "/", title: "奶群列表 - NaiList", description: "搜索并浏览奶龙群与奶站信息，查看学校或单位、群号和公开链接。登录后可提交与管理自己的奶群和奶站。", index: true},
	{path: "/terms", title: "用户协议 - NaiList", description: "NaiList 用户协议，说明奶群与奶站信息发布、账号使用及服务规则。", index: true},
	{path: "/privacy", title: "隐私政策 - NaiList", description: "NaiList 隐私政策，说明账号、奶表内容、Cookie、本地存储及访问统计的数据处理方式。", index: true},
}

var privatePages = []indexedPage{
	{path: "/manage", title: "管理奶表 - NaiList", description: "管理账号绑定信息以及自己提交的奶群和奶站。"},
	{path: "/admin", title: "站点概览 - NaiList", description: "站点管理后台。"},
	{path: "/admin/", title: "站点概览 - NaiList", description: "站点管理后台。"},
	{path: "/admin/users", title: "用户管理 - NaiList", description: "站点管理后台用户管理。"},
	{path: "/admin/groups", title: "奶群管理 - NaiList", description: "站点管理后台奶群管理。"},
	{path: "/admin/sites", title: "奶站管理 - NaiList", description: "站点管理后台奶站管理。"},
}

func pageMetadata(route, baseURL string) (string, string, string, bool) {
	if route == "/index.html" {
		route = "/"
	}
	for _, page := range indexablePages {
		if route == page.path {
			return page.title, page.description, baseURL + page.path, true
		}
	}
	for _, page := range privatePages {
		if route == page.path {
			return page.title, page.description, "", false
		}
	}
	return "", "", "", false
}

// Capture the configured HTML once at startup; assets remain embedded and unchanged.
func newWebHandler(cfg Config) (http.Handler, string) {
	origin, _ := umamiOrigin(cfg)
	configErr := ValidateWebConfig(cfg)
	extra := ""
	if origin != "" {
		extra = " " + origin
	}
	baseURL := strings.TrimRight(cfg.PublicURL, "/")
	if baseURL == "" {
		baseURL = "http://localhost:8080"
	}
	audioOrigin := "https://cdn.amoe.cc"
	audioPath := "https://cdn.amoe.cc/web-static/private/tomyjan-website/nailong/audio/"
	csp := "default-src 'self'; script-src 'self' 'wasm-unsafe-eval'" + extra + "; style-src 'self' https://cdn.amoe.cc; font-src 'self' https://cdn-file.hyperos.mi.com; img-src 'self' https: data: blob:; connect-src 'self'" + extra + " " + audioOrigin + "; media-src 'self' blob: " + audioPath + "; frame-ancestors 'none'; base-uri 'self'; form-action 'self'"
	files := web.Files()
	index, err := fs.ReadFile(files, "index.html")
	marker := "<!--__NAILIST_RUNTIME__-->"
	if err == nil && !bytes.Contains(index, []byte(marker)) {
		err = errors.New("missing runtime placeholder")
	}
	pageMarker := "<!--__NAILIST_PAGE_META__-->"
	if err == nil && !bytes.Contains(index, []byte(pageMarker)) {
		err = errors.New("missing page metadata placeholder")
	}
	if err != nil {
		slog.Error("准备内嵌前端失败", "error", err)
	}
	if configErr != nil {
		slog.Error("前端运行配置无效", "error", configErr)
	}
	runtimeHTML := `<meta name="nailist-version" content="` + html.EscapeString(cfg.Version) + `" />`
	runtimeHTML += `<meta name="nailist-commit" content="` + html.EscapeString(cfg.Commit) + `" />`
	runtimeHTML += `<meta name="nailist-base-url" content="` + html.EscapeString(baseURL) + `" />`
	if strings.TrimSpace(cfg.UmamiShareURL) != "" && configErr == nil {
		runtimeHTML += `<meta name="nailist-traffic" content="enabled" />`
	}
	if origin != "" {
		runtimeHTML += `<script defer src="` + html.EscapeString(cfg.UmamiScriptURL) + `" data-website-id="` + html.EscapeString(cfg.UmamiWebsiteID) + `"></script>`
	}
	index = bytes.Replace(index, []byte(marker), []byte(runtimeHTML), 1)
	pageHTML := make(map[string][]byte, len(indexablePages)+len(privatePages)+1)
	for _, page := range append(append([]indexedPage{}, indexablePages...), privatePages...) {
		pageURL := ""
		if page.index {
			pageURL = baseURL + page.path
		}
		robots := "noindex, nofollow"
		if page.index {
			robots = "index, follow"
		}
		meta := `<title>` + html.EscapeString(page.title) + `</title>`
		meta += `<meta name="description" content="` + html.EscapeString(page.description) + `" />`
		meta += `<meta name="robots" content="` + robots + `" />`
		if pageURL != "" {
			meta += `<link rel="canonical" href="` + html.EscapeString(pageURL) + `" />`
		}
		pageHTML[page.path] = bytes.Replace(index, []byte(pageMarker), []byte(meta), 1)
	}
	if home := pageHTML["/"]; len(home) > 0 {
		pageHTML["/index.html"] = home
	}
	resources := map[string]struct {
		file        string
		contentType string
	}{
		"/robots.txt":  {"robots.txt", "text/plain; charset=utf-8"},
		"/sitemap.xml": {"sitemap.xml", "application/xml; charset=utf-8"},
		"/llms.txt":    {"llms.txt", "text/markdown; charset=utf-8"},
	}
	discoveryFiles := make(map[string][]byte, len(resources))
	var discoveryErr error
	for route, resource := range resources {
		content, readErr := fs.ReadFile(files, resource.file)
		if readErr != nil {
			discoveryErr = errors.Join(discoveryErr, readErr)
			continue
		}
		discoveryFiles[route] = bytes.ReplaceAll(content, []byte("{{PUBLIC_URL}}"), []byte(baseURL))
	}
	if discoveryErr != nil {
		slog.Error("准备搜索与机器可读索引文件失败", "error", discoveryErr)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" && r.Method != "HEAD" {
			http.NotFound(w, r)
			return
		}
		if resource, ok := resources[r.URL.Path]; ok {
			if cfg.PublicURL == "" || discoveryErr != nil {
				http.Error(w, "站点地址未配置或索引资源缺失", http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("Content-Type", resource.contentType)
			w.Header().Set("Cache-Control", "public, max-age=300")
			http.ServeContent(w, r, resource.file, time.Time{}, bytes.NewReader(discoveryFiles[r.URL.Path]))
			return
		}
		if page, ok := pageHTML[r.URL.Path]; ok {
			if err != nil || configErr != nil {
				http.Error(w, "前端或统计配置无效，请检查配置并重新构建前端", http.StatusServiceUnavailable)
				return
			}
			_, _, _, indexable := pageMetadata(r.URL.Path, baseURL)
			if indexable {
				w.Header().Set("X-Robots-Tag", "index, follow")
			} else {
				w.Header().Set("X-Robots-Tag", "noindex, nofollow")
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(page))
			return
		}
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if info, err := fs.Stat(files, name); err == nil && !info.IsDir() {
			w.Header().Set("X-Robots-Tag", "noindex, nofollow")
			http.ServeFileFS(w, r, files, name)
			return
		}
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		http.NotFound(w, r)
	}), csp
}
