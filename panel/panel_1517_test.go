package main

// ---------- v1.4.117：审计预置 Adobe 新增＋Corel 改窄＋快速添加 ----------

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestVersion1517(t *testing.T) {
	if Version != "1.4.117" {
		t.Fatalf("Version 应为 1.4.117，实际 %q", Version)
	}
	vb, err := os.ReadFile("VERSION")
	if err != nil {
		t.Fatalf("读 VERSION 失败：%v", err)
	}
	if strings.TrimSpace(string(vb)) != "1.4.117" {
		t.Fatalf("VERSION 文件应为 1.4.117，实际 %q", strings.TrimSpace(string(vb)))
	}
}

func TestChangelog1517(t *testing.T) {
	b, err := os.ReadFile("../CHANGELOG.md")
	if err != nil {
		t.Fatalf("读 CHANGELOG 失败：%v", err)
	}
	s := string(b)
	if !strings.Contains(s, "### v1.4.117") {
		t.Fatal("CHANGELOG.md 里应有 ### v1.4.117 一节")
	}
	if strings.Index(s, "### v1.4.117") > strings.Index(s, "### v1.4.116") {
		t.Fatal("CHANGELOG.md 里 v1.4.117 一节应在 v1.4.116 之上（置顶）")
	}
	sec := s[strings.Index(s, "### v1.4.117"):]
	if i := strings.Index(sec[10:], "\n### v"); i >= 0 {
		sec = sec[:10+i]
	}
	for _, want := range []string{"Adobe", "正版校验", "Corel", "注册与授权验证", "快速添加", "自动补入", "启用状态"} {
		if !strings.Contains(sec, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.117 一节应提到：%s", want)
		}
	}
}

func TestTutorial1517(t *testing.T) {
	tut, err := os.ReadFile("../TUTORIAL.md")
	if err != nil {
		t.Fatalf("读 TUTORIAL.md 失败：%v", err)
	}
	for _, want := range []string{
		"面板版本现状以 **1.4.117** 为准",
		"pattern：" + presetCorelPattern,
		"pattern：" + presetAdobePattern,
		"名称：Adobe 软件联网检测域名拦截",
		"快速添加（1.4.117 起）",
		"*.example.com",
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
		"pattern：" + presetCorelPattern,
		"pattern：" + presetAdobePattern,
		"名称：Adobe 软件联网检测域名拦截",
		"快速添加（1.4.117 起）",
		`id="audit-quick-domain"`,
		`id="audit-quick-target"`,
		`id="audit-quick-add"`,
		`data-info="h213"`,
	} {
		if !strings.Contains(string(idx), want) {
			t.Fatalf("index.html 应同步：%s", want)
		}
	}
	if strings.Contains(string(idx), presetCorelPatternV1) || strings.Contains(string(tut), presetCorelPatternV1) {
		t.Fatal("教程里不应残留 Corel 旧预置 pattern")
	}
	app, err := os.ReadFile("web/app.js")
	if err != nil {
		t.Fatalf("读 app.js 失败：%v", err)
	}
	for _, want := range []string{`"h213"`, "quickAddAuditRule", "parseAuditQuickDomain", "预置七条"} {
		if !strings.Contains(string(app), want) {
			t.Fatalf("app.js 应含：%s", want)
		}
	}
}

// TestAdobePresetPattern1517 Adobe 预置只命中正版校验域名，
// 登录、授权服务、云端接口与同名后缀仿冒域名放行。
func TestAdobePresetPattern1517(t *testing.T) {
	re := regexp.MustCompile(presetAdobePattern)
	for _, host := range []string{
		"genuine.adobe.com", "prod.adobegenuine.com", "adobegenuine.com",
		"gc.adobe.com", "x.gc.adobe.com", "a.b.adobegenuine.com",
	} {
		if !re.MatchString(host) {
			t.Fatalf("Adobe 预置应命中 %s", host)
		}
	}
	for _, host := range []string{
		"ims-na1.adobelogin.com", "adobelogin.com", "lcs-cops.adobe.io",
		"licenses.adobe.com", "www.adobe.com", "adobe.com", "cc-api.adobe.io",
		"fakegc.adobe.com", "notgenuine.adobe.com.evil.com",
		"genuine.adobe.com.evil.com", "example.com",
	} {
		if re.MatchString(host) {
			t.Fatalf("Adobe 预置不应命中（应放行）%s", host)
		}
	}
	// 种子含七条预置，Adobe 默认禁用、预置标记。
	s := newTestSubServer(t)
	if len(s.cfg.AuditRules) != 7 {
		t.Fatalf("种子预置应 7 条，实际 %d", len(s.cfg.AuditRules))
	}
	r := s.findAuditRule("preset-adobe")
	if r == nil || r.Pattern != presetAdobePattern || r.Description != presetAdobeDescription ||
		r.Name != "Adobe 软件联网检测域名拦截" || r.Kind != auditRuleKindRegexp || !r.Preset || r.Enabled {
		t.Fatalf("种子 preset-adobe 不对：%+v", r)
	}
	if !s.cfg.AuditAdobePresetSeeded {
		t.Fatal("种子后 Adobe 补入标记应置位")
	}
}

// TestAdobePresetEnsure1517 补入三例：无规则补入默认禁用；
// 已有不改只置标记；标记置位后删除不再补入。
func TestAdobePresetEnsure1517(t *testing.T) {
	// 例一：老面板无 preset-adobe、标记未置位 → 补入默认禁用，幂等。
	s := &Server{cfg: PanelConfig{AuditRulesSeeded: true, AuditRules: []AuditRule{{
		ID: "preset-corel", Name: "Corel 软件联网检测域名拦截", Kind: auditRuleKindRegexp,
		Pattern: presetCorelPattern, Preset: true,
	}}}}
	if !s.ensureAdobePresetAuditRule() {
		t.Fatal("无 Adobe 预置时补入应返回改动")
	}
	r := s.findAuditRule("preset-adobe")
	if r == nil || r.Enabled || !r.Preset || r.Pattern != presetAdobePattern {
		t.Fatalf("补入的 Adobe 预置应默认禁用：%+v", r)
	}
	if !s.cfg.AuditAdobePresetSeeded || s.ensureAdobePresetAuditRule() {
		t.Fatal("补入后标记应置位且再跑无变化")
	}
	// 例二：已有 preset-adobe（用户改过并启用）→ 只置标记不改规则。
	s2 := &Server{cfg: PanelConfig{AuditRulesSeeded: true, AuditRules: []AuditRule{{
		ID: "preset-adobe", Name: "我改过的", Kind: auditRuleKindRegexp,
		Pattern: `(^|\.)example\.com$`, Enabled: true, Preset: true,
		CreatedAt: "2026-12-18T00:00:00Z",
	}}}}
	if !s2.ensureAdobePresetAuditRule() {
		t.Fatal("已有 Adobe 预置时置标记应返回改动")
	}
	r2 := s2.findAuditRule("preset-adobe")
	if r2.Name != "我改过的" || !r2.Enabled || r2.Pattern != `(^|\.)example\.com$` || len(s2.cfg.AuditRules) != 1 {
		t.Fatalf("已有 Adobe 预置不应被改：%+v", r2)
	}
	// 例三：标记已置位且规则已删 → 不再补入。
	s3 := &Server{cfg: PanelConfig{AuditRulesSeeded: true, AuditAdobePresetSeeded: true}}
	if s3.ensureAdobePresetAuditRule() || len(s3.cfg.AuditRules) != 0 {
		t.Fatalf("标记置位后删除不应补入：%+v", s3.cfg.AuditRules)
	}
}

// TestCorelPresetPattern1517 Corel 新预置只命中四验证域名，
// 官网与在线内容放行（放行样例含旧版会拦的域名）。
func TestCorelPresetPattern1517(t *testing.T) {
	re := regexp.MustCompile(presetCorelPattern)
	for _, host := range []string{
		"apps.corel.com", "mc.corel.com", "origin-mc.corel.com", "iws.corel.com",
		"x.apps.corel.com",
	} {
		if !re.MatchString(host) {
			t.Fatalf("Corel 新预置应命中 %s", host)
		}
	}
	for _, host := range []string{
		"www.corel.com", "corel.com", "www.corelstore.com",
		"apps.corel.com.evil.com", "fakeapps.corel.com", "example.com",
	} {
		if re.MatchString(host) {
			t.Fatalf("Corel 新预置不应命中（应放行）%s", host)
		}
	}
	s := newTestSubServer(t)
	r := s.findAuditRule("preset-corel")
	if r == nil || r.Pattern != presetCorelPattern || r.Description != presetCorelDescription {
		t.Fatalf("种子 preset-corel 应为新版：%+v", r)
	}
}

// TestCorelPresetMigration1517 迁移三例：旧预置未改→更新且
// Enabled 等字段保留；用户改过 pattern→不动；已是新版→无变化。
func TestCorelPresetMigration1517(t *testing.T) {
	s := &Server{cfg: PanelConfig{AuditRulesSeeded: true, AuditRules: []AuditRule{{
		ID: "preset-corel", Name: "Corel 软件联网检测域名拦截", Kind: auditRuleKindRegexp,
		Description: "旧说明", Pattern: presetCorelPatternV1, Enabled: true, Preset: true,
		CreatedAt: "2026-12-18T00:00:00Z", UpdatedAt: "2026-12-18T00:00:00Z",
	}}}}
	if !s.migrateCorelPresetAuditRule() {
		t.Fatal("旧预置未改时迁移应返回改动")
	}
	r := s.findAuditRule("preset-corel")
	if r.Pattern != presetCorelPattern || r.Description != presetCorelDescription ||
		!r.Enabled || !r.Preset || r.CreatedAt != "2026-12-18T00:00:00Z" ||
		r.Name != "Corel 软件联网检测域名拦截" {
		t.Fatalf("迁移后字段不对：%+v", r)
	}
	if s.migrateCorelPresetAuditRule() {
		t.Fatal("迁移应幂等")
	}
	// 未启用同样迁移且保持未启用。
	sOff := &Server{cfg: PanelConfig{AuditRules: []AuditRule{{
		ID: "preset-corel", Pattern: presetCorelPatternV1, Enabled: false, Preset: true,
	}}}}
	if !sOff.migrateCorelPresetAuditRule() || sOff.findAuditRule("preset-corel").Enabled {
		t.Fatal("未启用旧预置应迁移且保持未启用")
	}
	// 用户改过 pattern → 不动。
	s2 := &Server{cfg: PanelConfig{AuditRules: []AuditRule{{
		ID: "preset-corel", Pattern: `(^|\.)example\.com$`, Enabled: true, Preset: true,
	}}}}
	if s2.migrateCorelPresetAuditRule() || s2.findAuditRule("preset-corel").Pattern != `(^|\.)example\.com$` {
		t.Fatal("改过 pattern 的规则不应被迁移覆盖")
	}
	// 已是新版 / 无规则 → 无变化。
	s3 := &Server{cfg: PanelConfig{AuditRules: []AuditRule{{
		ID: "preset-corel", Pattern: presetCorelPattern, Preset: true,
	}}}}
	if s3.migrateCorelPresetAuditRule() {
		t.Fatal("已是新版不应再改")
	}
	s4 := &Server{cfg: PanelConfig{}}
	if s4.migrateCorelPresetAuditRule() {
		t.Fatal("无规则不应有迁移改动")
	}
}
