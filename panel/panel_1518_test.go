package main

// ---------- v1.4.118：审计预置 Adobe pattern 扩充 ----------

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestVersion1518(t *testing.T) {
	if Version != "1.4.118" {
		t.Fatalf("Version 应为 1.4.118，实际 %q", Version)
	}
	vb, err := os.ReadFile("VERSION")
	if err != nil {
		t.Fatalf("读 VERSION 失败：%v", err)
	}
	if strings.TrimSpace(string(vb)) != "1.4.118" {
		t.Fatalf("VERSION 文件应为 1.4.118，实际 %q", strings.TrimSpace(string(vb)))
	}
}

func TestChangelog1518(t *testing.T) {
	b, err := os.ReadFile("../CHANGELOG.md")
	if err != nil {
		t.Fatalf("读 CHANGELOG 失败：%v", err)
	}
	s := string(b)
	if !strings.Contains(s, "### v1.4.118") {
		t.Fatal("CHANGELOG.md 里应有 ### v1.4.118 一节")
	}
	if strings.Index(s, "### v1.4.118") > strings.Index(s, "### v1.4.117") {
		t.Fatal("CHANGELOG.md 里 v1.4.118 一节应在 v1.4.117 之上（置顶）")
	}
	sec := s[strings.Index(s, "### v1.4.118"):]
	if i := strings.Index(sec[10:], "\n### v"); i >= 0 {
		sec = sec[:10+i]
	}
	for _, want := range []string{"Adobe", "正版校验", "随机验证域名", "ic.adobe.io", "cc-api-data.adobe.io", "adobestats.io", "登录、授权与云端 AI", "自动迁移", "启用状态"} {
		if !strings.Contains(sec, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.118 一节应提到：%s", want)
		}
	}
}

func TestTutorial1518(t *testing.T) {
	tut, err := os.ReadFile("../TUTORIAL.md")
	if err != nil {
		t.Fatalf("读 TUTORIAL.md 失败：%v", err)
	}
	for _, want := range []string{
		"面板版本现状以 **1.4.118** 为准",
		"pattern：" + presetAdobePattern,
		"名称：Adobe 软件联网检测域名拦截",
		"Adobe 预置（1.4.117 新增，1.4.118 扩充）",
		"ic.adobe.io",
		"cc-api-data.adobe.io",
		"登录、授权与云端 AI 不拦",
	} {
		if !strings.Contains(string(tut), want) {
			t.Fatalf("TUTORIAL.md 应提到：%s", want)
		}
	}
	idx, err := os.ReadFile("web/index.html")
	if err != nil {
		t.Fatalf("读 index.html 失败：%v", err)
	}
	for _, want := range []string{
		"pattern：" + presetAdobePattern,
		"名称：Adobe 软件联网检测域名拦截",
		"Adobe 预置（1.4.117 新增，1.4.118 扩充）",
		"登录、授权与云端 AI 不拦",
	} {
		if !strings.Contains(string(idx), want) {
			t.Fatalf("index.html 应同步：%s", want)
		}
	}
	// 可复制块 pre 与 data-copy 两处都是新 pattern。
	if n := strings.Count(string(idx), presetAdobePattern); n < 2 {
		t.Fatalf("index.html 新 Adobe pattern 应出现至少 2 处（pre＋data-copy），实际 %d", n)
	}
	if strings.Contains(string(idx), presetAdobePatternV1) || strings.Contains(string(tut), presetAdobePatternV1) {
		t.Fatal("教程里不应残留 Adobe 旧预置 pattern")
	}
}

// TestAdobePresetPattern1518 Adobe 新预置命中正版校验与随机
// 验证域名，登录、授权、云端 AI 与仿冒域名放行（双列表）。
func TestAdobePresetPattern1518(t *testing.T) {
	re := regexp.MustCompile(presetAdobePattern)
	for _, host := range []string{
		// 原有正版校验域名（含子域名）。
		"genuine.adobe.com", "x.genuine.adobe.com",
		"adobegenuine.com", "prod.adobegenuine.com", "a.b.adobegenuine.com",
		"gc.adobe.com", "x.gc.adobe.com",
		// 应用内正版校验与 AGS 自更新（含子域名）。
		"ic.adobe.io", "x.ic.adobe.io",
		"cc-api-data.adobe.io", "x.cc-api-data.adobe.io",
		"agsupdate.adobe.com", "x.agsupdate.adobe.com",
		// 官方 Genuine 端点：gocart-web-prod-* 前缀的 elb 主机。
		"gocart-web-prod-abc123.elb.amazonaws.com",
		"gocart-web-prod-abc123.us-east-1.elb.amazonaws.com",
		// 恰好 10 位小写字母数字的随机验证域名。
		"abcdef1234.adobe.io", "0123456789.adobe.io", "a1b2c3d4e5.adobe.io",
		// adobestats.io 及全部子域名。
		"adobestats.io", "x.adobestats.io", "a.b.adobestats.io",
	} {
		if !re.MatchString(host) {
			t.Fatalf("Adobe 新预置应命中 %s", host)
		}
	}
	for _, host := range []string{
		// 登录、授权、云端与 AI 接口放行。
		"adobelogin.com", "ims-na1.adobelogin.com",
		"lcs-cops.adobe.io", "lcs-robs.adobe.io",
		"licenses.adobe.com", "lm.licenses.adobe.com",
		"www.adobe.com", "sensei.adobe.io",
		"cc-cdn.adobe.com", "ccmdls.adobe.com",
		"oobe.adobe.com", "p13n.adobe.io", "fonts.adobe.com",
		"cc-api.adobe.io", "adobe.com", "adobe.io", "example.com",
		// 非 gocart 前缀的 elb.amazonaws.com 放行。
		"other-123.elb.amazonaws.com", "elb.amazonaws.com",
		"gocart-web-prod.elb.amazonaws.com",
		// 随机域名位数不对或带连字符放行。
		"abcdef123.adobe.io", "abcdef12345.adobe.io",
		"abcde-1234.adobe.io", "a.abcdef1234.adobe.io",
		// 同名后缀与仿冒域名放行（两端锚定）。
		"ic.adobe.io.evil.com", "fakeic.adobe.io",
		"genuine.adobe.com.evil.com", "fakegc.adobe.com",
		"fakeadobestats.io", "adobestats.io.evil.com",
		"x.gocart-web-prod-abc123.elb.amazonaws.com",
		"gocart-web-prod-abc123.elb.amazonaws.com.evil.com",
		"fakegocart-web-prod-abc123.elb.amazonaws.com",
	} {
		if re.MatchString(host) {
			t.Fatalf("Adobe 新预置不应命中（应放行）%s", host)
		}
	}
	// 种子预置 pattern 为新版，默认禁用、预置标记、说明同步。
	s := newTestSubServer(t)
	if len(s.cfg.AuditRules) != 7 {
		t.Fatalf("种子预置应 7 条，实际 %d", len(s.cfg.AuditRules))
	}
	r := s.findAuditRule("preset-adobe")
	if r == nil || r.Pattern != presetAdobePattern || r.Description != presetAdobeDescription ||
		r.Name != "Adobe 软件联网检测域名拦截" || r.Kind != auditRuleKindRegexp || !r.Preset || r.Enabled {
		t.Fatalf("种子 preset-adobe 应为新版：%+v", r)
	}
	for _, want := range []string{"正版校验", "随机验证域名", "登录、授权与云端 AI 不拦"} {
		if !strings.Contains(presetAdobeDescription, want) {
			t.Fatalf("Adobe 预置说明应提到：%s", want)
		}
	}
}

// TestAdobePresetMigration1518 迁移三例：旧预置未改→更新且
// Enabled 等字段保留（启用/未启用各一）；用户改过 pattern→
// 不动；已是新版/无规则→无变化。幂等。
func TestAdobePresetMigration1518(t *testing.T) {
	s := &Server{cfg: PanelConfig{AuditRulesSeeded: true, AuditAdobePresetSeeded: true, AuditRules: []AuditRule{{
		ID: "preset-adobe", Name: "Adobe 软件联网检测域名拦截", Kind: auditRuleKindRegexp,
		Description: "旧说明", Pattern: presetAdobePatternV1, Enabled: true, Preset: true,
		CreatedAt: "2026-12-30T00:00:00Z", UpdatedAt: "2026-12-30T00:00:00Z",
	}}}}
	if !s.migrateAdobePresetAuditRule() {
		t.Fatal("旧预置未改时迁移应返回改动")
	}
	r := s.findAuditRule("preset-adobe")
	if r.Pattern != presetAdobePattern || r.Description != presetAdobeDescription ||
		!r.Enabled || !r.Preset || r.CreatedAt != "2026-12-30T00:00:00Z" ||
		r.Name != "Adobe 软件联网检测域名拦截" {
		t.Fatalf("迁移后字段不对：%+v", r)
	}
	if s.migrateAdobePresetAuditRule() {
		t.Fatal("迁移应幂等")
	}
	// 未启用同样迁移且保持未启用。
	sOff := &Server{cfg: PanelConfig{AuditRules: []AuditRule{{
		ID: "preset-adobe", Pattern: presetAdobePatternV1, Enabled: false, Preset: true,
	}}}}
	if !sOff.migrateAdobePresetAuditRule() || sOff.findAuditRule("preset-adobe").Enabled {
		t.Fatal("未启用旧预置应迁移且保持未启用")
	}
	if sOff.findAuditRule("preset-adobe").Pattern != presetAdobePattern {
		t.Fatal("未启用旧预置 pattern 应更新为新版")
	}
	// 用户改过 pattern → 不动。
	s2 := &Server{cfg: PanelConfig{AuditRules: []AuditRule{{
		ID: "preset-adobe", Pattern: `(^|\.)example\.com$`, Enabled: true, Preset: true,
	}}}}
	if s2.migrateAdobePresetAuditRule() || s2.findAuditRule("preset-adobe").Pattern != `(^|\.)example\.com$` {
		t.Fatal("改过 pattern 的规则不应被迁移覆盖")
	}
	// 已是新版 / 无规则 → 无变化。
	s3 := &Server{cfg: PanelConfig{AuditRules: []AuditRule{{
		ID: "preset-adobe", Pattern: presetAdobePattern, Preset: true,
	}}}}
	if s3.migrateAdobePresetAuditRule() {
		t.Fatal("已是新版不应再改")
	}
	s4 := &Server{cfg: PanelConfig{}}
	if s4.migrateAdobePresetAuditRule() {
		t.Fatal("无规则不应有迁移改动")
	}
}
