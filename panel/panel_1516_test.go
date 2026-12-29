package main

// ---------- v1.4.116：审计预置 Rhino 规则改窄＋旧预置迁移 ----------

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestVersion1516(t *testing.T) {
	if Version != "1.4.116" {
		t.Fatalf("Version 应为 1.4.116，实际 %q", Version)
	}
	vb, err := os.ReadFile("VERSION")
	if err != nil {
		t.Fatalf("读 VERSION 失败：%v", err)
	}
	if strings.TrimSpace(string(vb)) != "1.4.116" {
		t.Fatalf("VERSION 文件应为 1.4.116，实际 %q", strings.TrimSpace(string(vb)))
	}
}

func TestChangelog1516(t *testing.T) {
	b, err := os.ReadFile("../CHANGELOG.md")
	if err != nil {
		t.Fatalf("读 CHANGELOG 失败：%v", err)
	}
	s := string(b)
	if !strings.Contains(s, "### v1.4.116") {
		t.Fatal("CHANGELOG.md 里应有 ### v1.4.116 一节")
	}
	if strings.Index(s, "### v1.4.116") > strings.Index(s, "### v1.4.115") {
		t.Fatal("CHANGELOG.md 里 v1.4.116 一节应在 v1.4.115 之上（置顶）")
	}
	sec := s[strings.Index(s, "### v1.4.116"):]
	if i := strings.Index(sec[10:], "\n### v"); i >= 0 {
		sec = sec[:10+i]
	}
	for _, want := range []string{"Rhino", "授权验证与账号", "Enscape 接口", "自动迁移", "启用状态"} {
		if !strings.Contains(sec, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.116 一节应提到：%s", want)
		}
	}
}

func TestTutorial1516(t *testing.T) {
	tut, err := os.ReadFile("../TUTORIAL.md")
	if err != nil {
		t.Fatalf("读 TUTORIAL.md 失败：%v", err)
	}
	for _, want := range []string{
		"面板版本现状以 **1.4.116** 为准",
		"pattern：" + presetRhinoPattern,
		"只拦授权验证与账号域名",
		"自动更新为新版",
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
		"pattern：" + presetRhinoPattern,
		"Rhino 预置（1.4.116 起）只拦授权验证与账号域名",
	} {
		if !strings.Contains(string(idx), want) {
			t.Fatalf("index.html 应同步：%s", want)
		}
	}
	if strings.Contains(string(idx), presetRhinoPatternV1) || strings.Contains(string(tut), presetRhinoPatternV1) {
		t.Fatal("教程里不应残留 Rhino 旧预置 pattern")
	}
}

// TestRhinoPresetPattern1516 新预置只命中授权验证与账号域名，
// 官网、更新推送与 Enscape 接口放行（放行样例含旧版会拦的域名）。
func TestRhinoPresetPattern1516(t *testing.T) {
	re := regexp.MustCompile(presetRhinoPattern)
	for _, host := range []string{
		"api.mcneel.com", "api.mcneel.cn", "x.api.mcneel.com",
		"accounts.rhino3d.com", "accounts.rhino3d.cn", "sso.accounts.rhino3d.com",
	} {
		if !re.MatchString(host) {
			t.Fatalf("新预置应命中 %s", host)
		}
	}
	for _, host := range []string{
		"rhino3d.com", "www.rhino3d.com", "feed.rhino3d.com",
		"api2.enscape3d.com", "enscape3d.com", "mcneel.com", "example.com",
	} {
		if re.MatchString(host) {
			t.Fatalf("新预置不应命中（应放行）%s", host)
		}
	}
	// 种子写入的预置即新版 pattern 与说明。
	s := newTestSubServer(t)
	r := s.findAuditRule("preset-rhino")
	if r == nil || r.Pattern != presetRhinoPattern || r.Description != presetRhinoDescription {
		t.Fatalf("种子 preset-rhino 应为新版：%+v", r)
	}
}

// TestRhinoPresetMigration1516 迁移三例：旧预置未改→更新且
// Enabled 等字段保留；用户改过 pattern→不动；已是新版→无变化。
func TestRhinoPresetMigration1516(t *testing.T) {
	// 例一：旧预置未改（启用中）→ pattern/说明更新，其余保留；再跑幂等。
	s := &Server{cfg: PanelConfig{AuditRulesSeeded: true, AuditRules: []AuditRule{{
		ID: "preset-rhino", Name: "Rhino 软件联网检测域名拦截", Kind: auditRuleKindRegexp,
		Description: "旧说明", Pattern: presetRhinoPatternV1, Enabled: true, Preset: true,
		CreatedAt: "2026-12-18T00:00:00Z", UpdatedAt: "2026-12-18T00:00:00Z",
	}}}}
	if !s.migrateRhinoPresetAuditRule() {
		t.Fatal("旧预置未改时迁移应返回改动")
	}
	r := s.findAuditRule("preset-rhino")
	if r.Pattern != presetRhinoPattern || r.Description != presetRhinoDescription {
		t.Fatalf("迁移后应为新版 pattern/说明：%+v", r)
	}
	if !r.Enabled || !r.Preset || r.CreatedAt != "2026-12-18T00:00:00Z" || r.Name != "Rhino 软件联网检测域名拦截" {
		t.Fatalf("迁移应保留 Enabled/Preset/CreatedAt/Name：%+v", r)
	}
	if s.migrateRhinoPresetAuditRule() {
		t.Fatal("迁移应幂等：已是新版再跑不应改动")
	}

	// 例二：用户改过 pattern→不动。
	custom := `(^|\.)example\.com$`
	s2 := &Server{cfg: PanelConfig{AuditRulesSeeded: true, AuditRules: []AuditRule{{
		ID: "preset-rhino", Name: "自改", Kind: auditRuleKindRegexp,
		Description: "自改说明", Pattern: custom, Enabled: true, Preset: true,
	}}}}
	if s2.migrateRhinoPresetAuditRule() {
		t.Fatal("用户改过 pattern 时迁移不应改动")
	}
	if r2 := s2.findAuditRule("preset-rhino"); r2.Pattern != custom || r2.Description != "自改说明" {
		t.Fatalf("用户改过的规则应原样保留：%+v", r2)
	}

	// 例三：已是新版 / 规则不存在→无变化。
	s3 := &Server{cfg: PanelConfig{AuditRulesSeeded: true, AuditRules: []AuditRule{{
		ID: "preset-rhino", Kind: auditRuleKindRegexp,
		Description: presetRhinoDescription, Pattern: presetRhinoPattern, Preset: true,
	}}}}
	if s3.migrateRhinoPresetAuditRule() {
		t.Fatal("已是新版时迁移不应改动")
	}
	s4 := &Server{cfg: PanelConfig{AuditRulesSeeded: true}}
	if s4.migrateRhinoPresetAuditRule() {
		t.Fatal("无 preset-rhino 时迁移不应改动")
	}
}
