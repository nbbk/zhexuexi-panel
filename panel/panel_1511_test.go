package main

// 面板 1.4.111：面板 Logo 同步网页图标（favicon）。
//
//   - 设 Logo 后 index.html 的 icon link 指向带内容版本参数的
//     /favicon.ico，图标即 Logo 图（大图缩到 128px）；未设时
//     默认图标；换图/删图后版本与 ETag 随之失效。
//   - 登录页与后台同一份 index.html，icon link 在 head 里，
//     登录页同样显示；管理面板模式同样注入。
//   - PNG/JPG/GIF/WebP 四种 Logo 格式都能作图标。

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestVersion1511(t *testing.T) {
	if Version != "1.4.113" {
		t.Fatalf("Version 应为 1.4.113，实际 %q", Version)
	}
	vb, err := os.ReadFile("VERSION")
	if err != nil {
		t.Fatalf("读 VERSION 失败：%v", err)
	}
	if strings.TrimSpace(string(vb)) != "1.4.113" {
		t.Fatalf("VERSION 文件应为 1.4.113，实际 %q", strings.TrimSpace(string(vb)))
	}
}

func TestChangelog1511(t *testing.T) {
	b, err := os.ReadFile("../CHANGELOG.md")
	if err != nil {
		t.Fatalf("读 CHANGELOG 失败：%v", err)
	}
	s := string(b)
	if !strings.Contains(s, "### v1.4.113") {
		t.Fatal("CHANGELOG.md 里应有 ### v1.4.113 一节")
	}
	if strings.Index(s, "### v1.4.113") > strings.Index(s, "### v1.4.112") {
		t.Fatal("CHANGELOG.md 里 v1.4.113 一节应在 v1.4.113 之上（置顶）")
	}
	sec := s[strings.Index(s, "### v1.4.113"):]
	if i := strings.Index(sec[10:], "\n### v"); i >= 0 {
		sec = sec[:10+i]
	}
	for _, want := range []string{"realm", "镜像", "SHA256"} {
		if !strings.Contains(sec, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.113 一节应提到：%s", want)
		}
	}
	// v1.4.112 一节仍在下面，历史内容不动：仍提审计规则、audit_rules、0.1.21。
	sec112 := s[strings.Index(s, "### v1.4.112"):]
	if i := strings.Index(sec112[10:], "\n### v"); i >= 0 {
		sec112 = sec112[:10+i]
	}
	for _, want := range []string{"审计规则", "audit_rules", "0.1.21"} {
		if !strings.Contains(sec112, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.112 一节应仍提到：%s", want)
		}
	}
	if strings.Index(s, "### v1.4.112") > strings.Index(s, "### v1.4.111") {
		t.Fatal("CHANGELOG.md 里 v1.4.112 一节应在 v1.4.111 之上（历史）")
	}
	// v1.4.111 一节仍在下面，历史内容不动：仍提 favicon、浏览器标签图标、128px。
	sec111 := s[strings.Index(s, "### v1.4.111"):]
	if i := strings.Index(sec111[10:], "\n### v"); i >= 0 {
		sec111 = sec111[:10+i]
	}
	for _, want := range []string{"favicon", "浏览器标签图标", "128px"} {
		if !strings.Contains(sec111, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.111 一节应仍提到：%s", want)
		}
	}
	if strings.Index(s, "### v1.4.111") > strings.Index(s, "### v1.4.110") {
		t.Fatal("CHANGELOG.md 里 v1.4.111 一节应在 v1.4.110 之上（历史）")
	}
	tut, err := os.ReadFile("../TUTORIAL.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"面板版本现状以 **1.4.113** 为准", "浏览器标签图标", "favicon", "128px"} {
		if !strings.Contains(string(tut), want) {
			t.Fatalf("TUTORIAL.md 应提到：%s", want)
		}
	}
	idx, err := os.ReadFile("web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"__FAVICON_LINK__", "浏览器标签图标", "favicon"} {
		if !strings.Contains(string(idx), want) {
			t.Fatalf("教程页/设置页 index.html 应同步：%s", want)
		}
	}
}

// faviconTestImage 生成指定尺寸与颜色的测试图并按格式编码。
func faviconTestImage(t *testing.T, w, h int, c color.NRGBA, format string) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	var err error
	switch format {
	case "png":
		err = png.Encode(&buf, img)
	case "jpeg":
		err = jpeg.Encode(&buf, img, nil)
	case "gif":
		err = gif.Encode(&buf, img, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func faviconGet(t *testing.T, s *Server, target string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("GET", target, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, req)
	return rec
}

func faviconIndex(t *testing.T, s *Server) string {
	t.Helper()
	rec := faviconGet(t, s, "/", nil)
	if rec.Code != 200 {
		t.Fatalf("GET / 应 200，实际 %d", rec.Code)
	}
	return rec.Body.String()
}

// TestFaviconDefaultNoLogo 未设 Logo：index 含默认图标 link（登录页
// 同一份文档），/favicon.ico 返回默认 SVG，ETag/缓存口径正确。
func TestFaviconDefaultNoLogo(t *testing.T) {
	s := newTestSubServer(t)
	html := faviconIndex(t, s)
	if strings.Contains(html, "__FAVICON_LINK__") || strings.Contains(html, "__FAVICON_VERSION__") {
		t.Fatal("index.html 不应残留 favicon 占位符")
	}
	if !strings.Contains(html, `<link rel="icon" id="panel-favicon" href="/favicon.ico?v=default">`) {
		t.Fatal("未设 Logo 时 icon link 应指向默认图标版本")
	}
	if !strings.Contains(html, `id="login-view"`) {
		t.Fatal("index 应含登录页（icon link 在 head，登录页同样显示）")
	}
	if !strings.Contains(html, `"/favicon.ico?v=default"`) {
		t.Fatal("manifest icons 应指向默认图标")
	}
	rec := faviconGet(t, s, "/favicon.ico", nil)
	if rec.Code != 200 {
		t.Fatalf("GET /favicon.ico 应 200，实际 %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/svg+xml" {
		t.Fatalf("默认图标应是 SVG，实际 %s", ct)
	}
	if !strings.Contains(rec.Body.String(), "管") {
		t.Fatal("默认图标应是蓝底管字")
	}
	if et := rec.Header().Get("ETag"); et != `"default"` {
		t.Fatalf("默认图标 ETag 应为 \"default\"，实际 %s", et)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("不带版本参数应 no-cache 重新验证，实际 %s", cc)
	}
	rec = faviconGet(t, s, "/favicon.ico?v=default", nil)
	if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Fatalf("带当前版本参数应长缓存 immutable，实际 %s", cc)
	}
	rec = faviconGet(t, s, "/favicon.ico", map[string]string{"If-None-Match": `"default"`})
	if rec.Code != 304 {
		t.Fatalf("ETag 未变应 304，实际 %d", rec.Code)
	}
	// 管理面板模式同样注入图标 link。
	s.cfg.ManagerOnly = true
	if html := faviconIndex(t, s); !strings.Contains(html, `rel="icon"`) {
		t.Fatal("管理面板模式 index 应含 icon link")
	}
	s.cfg.ManagerOnly = false
	// IP 白名单外也能拿图标（与 /logo 同口径，登录页要显示）。
	s.cfg.IPWhitelist = []string{"10.0.0.1"}
	if rec := faviconGet(t, s, "/favicon.ico", nil); rec.Code != 200 {
		t.Fatalf("白名单外 GET /favicon.ico 应 200，实际 %d", rec.Code)
	}
	s.cfg.IPWhitelist = nil
}

// TestFaviconFromLogo 设 Logo 后 favicon 指向 Logo 图：大图缩到
// 128px、版本=内容哈希、换图后版本/ETag 失效、删图回默认。
func TestFaviconFromLogo(t *testing.T) {
	s := newTestSubServer(t)
	big := faviconTestImage(t, 512, 256, color.NRGBA{R: 200, G: 30, B: 30, A: 255}, "png")
	rec := testLogoUpload(t, s, "logo.png", big)
	if rec.Code != 200 {
		t.Fatalf("上传 Logo 应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	var up struct {
		FaviconVersion string `json:"favicon_version"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &up); err != nil || up.FaviconVersion == "" || up.FaviconVersion == "default" {
		t.Fatalf("上传响应应带 favicon_version，实际 %s", rec.Body.String())
	}
	v1 := up.FaviconVersion
	if v1 != s.faviconVersion() {
		t.Fatalf("favicon_version 应与当前版本一致：%s vs %s", v1, s.faviconVersion())
	}
	html := faviconIndex(t, s)
	if !strings.Contains(html, `href="/favicon.ico?v=`+v1+`"`) {
		t.Fatal("设 Logo 后 icon link 应指向带版本参数的 favicon")
	}
	rec = faviconGet(t, s, "/favicon.ico?v="+v1, nil)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("favicon 应 200 image/png，实际 %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Width != 128 || cfg.Height != 64 {
		t.Fatalf("大图图标应等比缩到 128x64，实际 %dx%d", cfg.Width, cfg.Height)
	}
	if rec.Body.Len() >= len(big) {
		t.Fatalf("缩放后图标应小于原图：%d vs %d", rec.Body.Len(), len(big))
	}
	if et := rec.Header().Get("ETag"); et != `"`+v1+`"` {
		t.Fatalf("ETag 应为版本，实际 %s", et)
	}
	// 页面内 Logo 仍是原图，不受图标缩放影响。
	rec = faviconGet(t, s, "/logo", nil)
	if !bytes.Equal(rec.Body.Bytes(), big) {
		t.Fatal("GET /logo 应仍是原图")
	}

	// 换一张图：版本变化，旧 ETag 不再命中（缓存失效）。
	other := faviconTestImage(t, 64, 64, color.NRGBA{R: 30, G: 30, B: 200, A: 255}, "png")
	if rec := testLogoUpload(t, s, "logo2.png", other); rec.Code != 200 {
		t.Fatalf("换 Logo 应 200，实际 %d", rec.Code)
	}
	v2 := s.faviconVersion()
	if v2 == v1 || v2 == "default" {
		t.Fatalf("换图后版本应变化：%s -> %s", v1, v2)
	}
	if html := faviconIndex(t, s); !strings.Contains(html, `href="/favicon.ico?v=`+v2+`"`) {
		t.Fatal("换图后 icon link 应指向新版本")
	}
	rec = faviconGet(t, s, "/favicon.ico", map[string]string{"If-None-Match": `"` + v1 + `"`})
	if rec.Code != 200 {
		t.Fatalf("旧 ETag 应失效返回 200，实际 %d", rec.Code)
	}
	if !bytes.Equal(rec.Body.Bytes(), other) {
		t.Fatal("小图（≤128px）图标应原样输出")
	}

	// 删图：回默认图标。
	req := httptest.NewRequest("DELETE", "/api/v1/settings/logo", nil)
	drec := httptest.NewRecorder()
	s.handleLogoDelete(drec, req)
	if drec.Code != 200 {
		t.Fatalf("删 Logo 应 200，实际 %d", drec.Code)
	}
	if s.faviconVersion() != "default" {
		t.Fatal("删图后版本应回 default")
	}
	if html := faviconIndex(t, s); !strings.Contains(html, `href="/favicon.ico?v=default"`) {
		t.Fatal("删图后 icon link 应回默认图标")
	}
	rec = faviconGet(t, s, "/favicon.ico", nil)
	if rec.Header().Get("Content-Type") != "image/svg+xml" {
		t.Fatal("删图后 favicon 应回默认 SVG")
	}
}

// TestFaviconFormats JPG/GIF/WebP 都能作图标；损坏图片回落默认图。
func TestFaviconFormats(t *testing.T) {
	s := newTestSubServer(t)
	// JPG 大图：缩到 128px 转 PNG。
	jpg := faviconTestImage(t, 256, 256, color.NRGBA{R: 20, G: 180, B: 20, A: 255}, "jpeg")
	if rec := testLogoUpload(t, s, "logo.jpg", jpg); rec.Code != 200 {
		t.Fatalf("上传 JPG 应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	rec := faviconGet(t, s, "/favicon.ico", nil)
	if rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("JPG 大图图标应转 PNG，实际 %s", rec.Header().Get("Content-Type"))
	}
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(rec.Body.Bytes())); err != nil || cfg.Width != 128 || cfg.Height != 128 {
		t.Fatalf("JPG 图标应缩到 128x128，实际 %+v err=%v", cfg, err)
	}
	// GIF 小图：原样输出（动画不丢）。
	g := faviconTestImage(t, 32, 32, color.NRGBA{R: 180, G: 180, B: 20, A: 255}, "gif")
	if rec := testLogoUpload(t, s, "logo.gif", g); rec.Code != 200 {
		t.Fatalf("上传 GIF 应 200，实际 %d", rec.Code)
	}
	rec = faviconGet(t, s, "/favicon.ico", nil)
	if rec.Header().Get("Content-Type") != "image/gif" || !bytes.Equal(rec.Body.Bytes(), g) {
		t.Fatal("GIF 小图图标应原样输出")
	}
	// WebP：标准库不能解码，原样输出。
	webp := append([]byte("RIFF\x10\x00\x00\x00WEBPVP8 "), make([]byte, 16)...)
	if rec := testLogoUpload(t, s, "logo.webp", webp); rec.Code != 200 {
		t.Fatalf("上传 WebP 应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	rec = faviconGet(t, s, "/favicon.ico", nil)
	if rec.Header().Get("Content-Type") != "image/webp" || !bytes.Equal(rec.Body.Bytes(), webp) {
		t.Fatal("WebP 图标应原样输出")
	}
	// 损坏的 PNG（只有文件头）：图标回落默认图，面板照常打开。
	fake := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 'f', 'a', 'k', 'e'}
	if rec := testLogoUpload(t, s, "logo.png", fake); rec.Code != 200 {
		t.Fatalf("上传 PNG 头文件应 200，实际 %d", rec.Code)
	}
	rec = faviconGet(t, s, "/favicon.ico", nil)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/svg+xml" {
		t.Fatalf("损坏图片图标应回落默认 SVG，实际 %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
}
