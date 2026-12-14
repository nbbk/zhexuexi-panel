package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// ---------- 面板 Logo（v1.3.20） ----------
//
// 文件存在 PANEL_HOME/logo（更新不丢，面板安装/更新只换二进制与前端文件，
// 不动 PANEL_HOME）；MIME 只记在 config.json 的 logo_mime 里。
// 显示位置：面板左上角（侧边栏品牌旁）与登录页面板名称上方，都是圆形；
// v1.4.111 起同一张图同步为网页图标（favicon，见文件下方 handleFavicon），
// 登录页与后台（管理面板/完整面板同一套前端）浏览器标签都显示。
// GET /logo 是公开端点（登录页未登录也要显示），不走会话认证；
// 上传/删除走会话认证。备份 JSON 不含 Logo 文件（和密码哈希、令牌一样），
// 整机迁移后须重新上传一次。

// logo 文件名与大小上限：2MB，只接受图片。
const logoMaxBytes = 2 << 20

func (s *Server) logoPath() string {
	return filepath.Join(s.env.PanelHome, "logo")
}

func (s *Server) logoExists() bool {
	if s.cfg.LogoMime == "" {
		return false
	}
	st, err := os.Stat(s.logoPath())
	return err == nil && st.Size() > 0
}

// handleLogo 公开读取 Logo：有就返回文件（Content-Type 按上传时嗅探到的
// MIME），没有就 404（前端显示默认样式）。Cache-Control 用 no-cache，
// 换了 Logo 后立即生效，不用等缓存过期。
func (s *Server) handleLogo(w http.ResponseWriter, r *http.Request) {
	data, err := os.ReadFile(s.logoPath())
	if err != nil || len(data) == 0 {
		http.NotFound(w, r)
		return
	}
	mime := s.cfg.LogoMime
	if mime == "" {
		mime = http.DetectContentType(data)
	}
	if !strings.HasPrefix(mime, "image/") {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(data)
}

// handleLogoUpload 上传 Logo（会话认证）：multipart 表单，字段名 logo。
// 只接受 PNG/JPEG/GIF/WebP（按文件头嗅探，不信扩展名与客户端传的 MIME），
// 超过 2MB 拒绝。保存到 PANEL_HOME/logo（600 权限），MIME 记进 config.json。
func (s *Server) handleLogoUpload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, logoMaxBytes+1024*1024)
	if err := r.ParseMultipartForm(logoMaxBytes + 1024*1024); err != nil {
		writeJSON(w, 400, errResp("上传失败：文件太大（上限 2MB）或格式不对"))
		return
	}
	f, _, err := r.FormFile("logo")
	if err != nil {
		writeJSON(w, 400, errResp("请选择一张图片上传"))
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, logoMaxBytes+1))
	if err != nil {
		writeJSON(w, 400, errResp("读取图片失败"))
		return
	}
	if len(data) > logoMaxBytes {
		writeJSON(w, 400, errResp("图片太大（上限 2MB），请压缩后再传"))
		return
	}
	mime := http.DetectContentType(data)
	switch mime {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
	default:
		writeJSON(w, 400, errResp("只支持 PNG、JPG、GIF、WebP 图片"))
		return
	}
	oldMime := s.cfg.LogoMime
	if err := writeFileAtomic(s.logoPath(), data, 0o600); err != nil {
		writeJSON(w, 500, errResp("保存失败："+err.Error()))
		return
	}
	s.cfg.LogoMime = mime
	if err := s.saveConfig(); err != nil {
		s.cfg.LogoMime = oldMime
		writeJSON(w, 500, errResp("保存失败："+err.Error()))
		return
	}
	s.audit(s.currentUser(r), "上传面板 Logo", "", "成功", "文件已存好，更新不丢")
	writeJSON(w, 200, okResp(map[string]any{"has_logo": true, "mime": mime, "favicon_version": s.faviconVersion()}))
}

// handleLogoDelete 删除 Logo（会话认证）：删文件、清 MIME，之后显示默认样式。
func (s *Server) handleLogoDelete(w http.ResponseWriter, r *http.Request) {
	if !s.logoExists() {
		writeJSON(w, 400, errResp("本来就没有 Logo"))
		return
	}
	_ = os.Remove(s.logoPath())
	oldMime := s.cfg.LogoMime
	s.cfg.LogoMime = ""
	if err := s.saveConfig(); err != nil {
		s.cfg.LogoMime = oldMime
		writeJSON(w, 500, errResp("保存失败："+err.Error()))
		return
	}
	s.audit(s.currentUser(r), "删除面板 Logo", "", "成功", "已恢复默认样式")
	writeJSON(w, 200, okResp(map[string]any{"has_logo": false, "favicon_version": s.faviconVersion()}))
}

// ---------- 网页图标 favicon（v1.4.111） ----------
//
// 设置了面板 Logo 后，浏览器标签图标自动用同一张图；没设置时用默认
// 图标（与页面默认样式同款的蓝底「管」字）。实现口径：
//   - index.html 里是占位符 __FAVICON_LINK__，服务端渲染时注入
//     <link rel="icon" href="/favicon.ico?v=<版本>">（与面板名称占位符
//     同一做法，登录页与后台共用同一份 index.html，两处都生效；
//     管理面板与完整面板同一套前端，同样生效）。
//   - 版本 = Logo 文件内容的 SHA-256 前 16 位十六进制；换图/删图后
//     版本随之变化，index.html 本身 no-cache，刷新页面即拿到新图标
//     地址，不会被浏览器 favicon 缓存钉在旧图上。带当前版本参数的
//     图标响应可长缓存（immutable），不带/带旧版本的响应 no-cache +
//     ETag 重新验证。上传/删除后前端还会即时把 link 换成新版本，
//     当前标签不用刷新就跟着变（个别浏览器对已打开标签的图标更新
//     有延迟，关掉标签重新打开即是新图）。
//   - 图标尺寸：PNG/JPG/GIF 超过 128px 时服务端等比缩到最长边
//     128px 再转 PNG 输出（标签图标实际只显示 16–64px，128px 够
//     高清屏与主屏幕图标用），避免一张 2MB 大图为一个小图标整张
//     下载；不超过 128px 的原样输出（GIF 动画不丢）。WebP 标准库
//     不能解码，原样输出（上传上限 2MB 兜底），支持 WebP 图标的
//     浏览器直接显示。像素数超过 4096×4096 的图不解码缩放（防低
//     内存机器解码爆内存），图标回落默认图，页面内 Logo 显示不受
//     影响。解码失败（文件损坏）同样回落默认图，不影响面板打开。
//   - GET /favicon.ico 是公开端点（登录页未登录也要显示），不走
//     会话认证与 IP 白名单，与 /logo 同口径；浏览器直接请求默认
//     路径 /favicon.ico 也拿到同一张图。

const faviconMaxDim = 128
const faviconMaxPixels = 4096 * 4096

// defaultFaviconSVG 没设置 Logo 时的默认图标：蓝底圆角方块＋白字
// 「管」，与页面内默认 Logo 样式一致。
const defaultFaviconSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64" rx="14" fill="#2B7FFF"/><text x="32" y="45" font-size="36" text-anchor="middle" fill="#ffffff" font-family="sans-serif">管</text></svg>`

// faviconVersion 当前图标版本：有 Logo 时是文件内容哈希前 16 位，
// 没 Logo 时是 "default"。换图/删图后版本必然变化（内容不同哈希
// 不同），是 favicon 缓存失效的依据。
func (s *Server) faviconVersion() string {
	if !s.logoExists() {
		return "default"
	}
	data, err := os.ReadFile(s.logoPath())
	if err != nil || len(data) == 0 {
		return "default"
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])[:16]
}

// faviconLinkHTML 服务端注入 index.html 的图标 link（icon +
// apple-touch-icon 同一张图）。不写 type：图标实际格式随 Logo
// 而变（PNG/WebP/默认 SVG），由响应 Content-Type 决定。
func (s *Server) faviconLinkHTML() string {
	v := s.faviconVersion()
	return `<link rel="icon" id="panel-favicon" href="/favicon.ico?v=` + v + `">` +
		`<link rel="apple-touch-icon" id="panel-touch-icon" href="/favicon.ico?v=` + v + `">`
}

// favicon 渲染结果缓存：按版本只留一份，同一张 Logo 不重复解码缩放。
var faviconCache struct {
	sync.Mutex
	version string
	data    []byte
	mime    string
}

// faviconData 返回当前图标的字节与 MIME：有 Logo 用 Logo（大图
// 缩放），没有/损坏/像素过大用默认 SVG。
func (s *Server) faviconData() ([]byte, string, string) {
	version := s.faviconVersion()
	faviconCache.Lock()
	if faviconCache.version == version && faviconCache.data != nil {
		data, mime := faviconCache.data, faviconCache.mime
		faviconCache.Unlock()
		return data, mime, version
	}
	faviconCache.Unlock()

	data, mime := []byte(defaultFaviconSVG), "image/svg+xml"
	if version != "default" {
		if raw, err := os.ReadFile(s.logoPath()); err == nil && len(raw) > 0 {
			if out, outMime, ok := renderFavicon(raw, s.cfg.LogoMime); ok {
				data, mime = out, outMime
			}
		}
	}
	faviconCache.Lock()
	faviconCache.version, faviconCache.data, faviconCache.mime = version, data, mime
	faviconCache.Unlock()
	return data, mime, version
}

// renderFavicon 把 Logo 原图变成图标字节：WebP 原样；PNG/JPG/GIF
// 不超过 128px 原样，超过等比缩到 128px 转 PNG。像素过大或解码
// 失败返回 ok=false（调用方回落默认图）。
func renderFavicon(raw []byte, mime string) ([]byte, string, bool) {
	if mime == "" {
		mime = http.DetectContentType(raw)
	}
	if mime == "image/webp" {
		return raw, mime, true
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, "", false
	}
	if int64(cfg.Width)*int64(cfg.Height) > faviconMaxPixels {
		return nil, "", false
	}
	if cfg.Width <= faviconMaxDim && cfg.Height <= faviconMaxDim {
		return raw, mime, true
	}
	var img image.Image
	switch mime {
	case "image/png":
		img, err = png.Decode(bytes.NewReader(raw))
	case "image/jpeg":
		img, err = jpeg.Decode(bytes.NewReader(raw))
	case "image/gif":
		img, err = gif.Decode(bytes.NewReader(raw))
	default:
		return nil, "", false
	}
	if err != nil {
		return nil, "", false
	}
	dw, dh := cfg.Width, cfg.Height
	if dw >= dh {
		dh = dh * faviconMaxDim / dw
		dw = faviconMaxDim
	} else {
		dw = dw * faviconMaxDim / dh
		dh = faviconMaxDim
	}
	if dw < 1 {
		dw = 1
	}
	if dh < 1 {
		dh = 1
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, scaleImageBox(img, dw, dh)); err != nil {
		return nil, "", false
	}
	return buf.Bytes(), "image/png", true
}

// scaleImageBox 区域平均缩放：每个目标像素取对应源图区域的平均色
// （含透明度），Logo 缩小后边缘不锯齿。
func scaleImageBox(src image.Image, dw, dh int) image.Image {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		y0 := sb.Min.Y + y*sh/dh
		y1 := sb.Min.Y + (y+1)*sh/dh
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < dw; x++ {
			x0 := sb.Min.X + x*sw/dw
			x1 := sb.Min.X + (x+1)*sw/dw
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var r, g, b, a, n uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					c := color.NRGBAModel.Convert(src.At(sx, sy)).(color.NRGBA)
					r += uint64(c.R)
					g += uint64(c.G)
					b += uint64(c.B)
					a += uint64(c.A)
					n++
				}
			}
			dst.SetNRGBA(x, y, color.NRGBA{
				R: uint8(r / n), G: uint8(g / n),
				B: uint8(b / n), A: uint8(a / n),
			})
		}
	}
	return dst
}

// handleFavicon 公开读取网页图标：有 Logo 返回 Logo 图标，没有
// 返回默认图标。ETag = 版本；带当前版本参数的请求长缓存，
// 其余 no-cache 重新验证，换图后旧缓存不会一直生效。
func (s *Server) handleFavicon(w http.ResponseWriter, r *http.Request) {
	data, mime, version := s.faviconData()
	etag := `"` + version + `"`
	w.Header().Set("ETag", etag)
	if r.URL.Query().Get("v") == version {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	if match := r.Header.Get("If-None-Match"); match == etag || match == "*" {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", mime)
	_, _ = w.Write(data)
}
