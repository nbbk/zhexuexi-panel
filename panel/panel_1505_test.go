package main

// 面板 1.4.105：在线统计独立页面＋用户管理表恢复原列布局。
//
//   - 左侧导航新增「在线统计」，管理面板与完整面板都显示；
//     三卡（当前在线/今日活跃/从未活跃）＋用户表（筛选/排序/
//     搜索/分页）。
//   - 今日活跃按服务器本地时区零点判定；从未活跃单独计数。
//   - 用户列表接口带 today_active_count/never_active_count；
//     流量看板 status 带 online_users/total_users（管理面板
//     总览在线卡与完整面板总览卡同一口径）。

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestVersion1505(t *testing.T) {
	if Version != "1.4.106" {
		t.Fatalf("Version 应为 1.4.106，实际 %q", Version)
	}
	vb, err := os.ReadFile("VERSION")
	if err != nil {
		t.Fatalf("读 VERSION 失败：%v", err)
	}
	if strings.TrimSpace(string(vb)) != "1.4.106" {
		t.Fatalf("VERSION 文件应为 1.4.106，实际 %q", strings.TrimSpace(string(vb)))
	}
}

func TestChangelog1505(t *testing.T) {
	b, err := os.ReadFile("../CHANGELOG.md")
	if err != nil {
		t.Fatalf("读 CHANGELOG 失败：%v", err)
	}
	s := string(b)
	if !strings.Contains(s, "### v1.4.105") {
		t.Fatal("CHANGELOG.md 里应有 ### v1.4.105 一节")
	}
	if strings.Index(s, "### v1.4.105") > strings.Index(s, "### v1.4.104") {
		t.Fatal("CHANGELOG.md 里 v1.4.105 一节应在 v1.4.104 之上（置顶）")
	}
	sec := s[strings.Index(s, "### v1.4.105"):]
	if i := strings.Index(sec[10:], "\n### v"); i >= 0 {
		sec = sec[:10+i]
	}
	for _, want := range []string{"在线统计", "独立页面", "今日活跃"} {
		if !strings.Contains(sec, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.105 一节应提到：%s", want)
		}
	}
	sec104 := s[strings.Index(s, "### v1.4.104"):]
	if i := strings.Index(sec104[10:], "\n### v"); i >= 0 {
		sec104 = sec104[:10+i]
	}
	for _, want := range []string{"在线", "离线", "最近活跃"} {
		if !strings.Contains(sec104, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.104 一节应仍提到：%s", want)
		}
	}
	if strings.Index(s, "### v1.4.104") > strings.Index(s, "### v1.4.103") {
		t.Fatal("CHANGELOG.md 里 v1.4.104 一节应在 v1.4.103 之上（历史）")
	}
}

func TestTutorial1505(t *testing.T) {
	tut, err := os.ReadFile("../TUTORIAL.md")
	if err != nil {
		t.Fatalf("读 TUTORIAL.md 失败：%v", err)
	}
	s := string(tut)
	if !strings.Contains(s, "面板版本现状以 **1.4.106** 为准") {
		t.Fatal("TUTORIAL.md 版本现状句应是 1.4.106")
	}
	for _, want := range []string{"在线统计", "今日活跃", "从未活跃", "管理面板与完整面板都有"} {
		if !strings.Contains(s, want) {
			t.Fatalf("TUTORIAL.md 应提到：%s", want)
		}
	}
	ih, err := os.ReadFile("web/index.html")
	if err != nil {
		t.Fatalf("读 index.html 失败：%v", err)
	}
	html := string(ih)
	for _, want := range []string{`id="page-onlinestats"`, `id="online-stats-search"`, `id="online-stats-filter"`, `id="online-stats-sort"`, `id="online-stats-body"`, `data-info="h205"`} {
		if !strings.Contains(html, want) {
			t.Fatalf("index.html 缺 1.4.106：%s", want)
		}
	}
	for _, gone := range []string{`id="sub-user-online-filter"`, `id="sub-user-sort"`} {
		if strings.Contains(html, gone) {
			t.Fatalf("index.html 用户表工具栏应已撤：%s", gone)
		}
	}
	aj, err := os.ReadFile("web/app.js")
	if err != nil {
		t.Fatalf("读 app.js 失败：%v", err)
	}
	js := string(aj)
	for _, want := range []string{
		"'onlinestats', title: '在线统计'",
		"MANAGER_PAGES = ['trafficdash', 'central', 'subscription', 'onlinestats', 'nodes', 'subconvert', 'tutorial', 'settings']",
		"loadOnlineStats", "renderOnlineStats", "dash-online-users", "data-goto-onlinestats",
		"goto('onlinestats')",
	} {
		if !strings.Contains(js, want) {
			t.Fatalf("app.js 缺 1.4.106 前端：%s", want)
		}
	}
	if strings.Contains(js, "<th>在线状态</th><th class=\"col-last-active\">") {
		t.Fatal("用户管理表不应再有在线状态/最近活跃两列")
	}
	cssB, err := os.ReadFile("web/style.css")
	if err != nil {
		t.Fatalf("读 style.css 失败：%v", err)
	}
	css := string(cssB)
	for _, want := range []string{
		".user-table-wrap table{min-width:980px}",
		".user-table-wrap td:nth-child(3){min-width:96px;white-space:nowrap}",
		".online-table-wrap table{min-width:640px}",
	} {
		if !strings.Contains(css, want) {
			t.Fatalf("style.css 缺 1.4.105 列宽口径：%s", want)
		}
	}
}

// TestOnlineStatsCounts1505 今日活跃按服务器本地时区零点判定、
// 从未活跃单独计数；列表接口带三卡计数。
func TestOnlineStatsCounts1505(t *testing.T) {
	t.Setenv("PANEL_INITIAL_PASSWORD", "test-password-1505")
	s, err := newServer(Env{PanelHome: t.TempDir(), RealmDir: t.TempDir(), KitDir: t.TempDir(), Port: 11111})
	if err != nil {
		t.Fatalf("newServer: %v", err)
	}
	s.cfg.SubUsers = []SubUser{
		{ID: "su-111111111111", Name: "在线的"},
		{ID: "su-222222222222", Name: "今天用过的"},
		{ID: "su-333333333333", Name: "昨天用过的"},
		{ID: "su-444444444444", Name: "没用过的"},
	}
	now := time.Now()
	y, m, d := now.Date()
	dayStart := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	s.userTraffic.markActiveBatch([]string{"subuser:su-111111111111"}, now.Add(-time.Minute))
	// 今天零点整算今日活跃（但不在线，除非现在就在零点后 5 分钟内）。
	s.userTraffic.markActiveBatch([]string{"subuser:su-222222222222"}, dayStart)
	s.userTraffic.markActiveBatch([]string{"subuser:su-333333333333"}, dayStart.Add(-time.Second))
	online, total, today, never := s.onlineStatsCounts(now)
	if total != 4 || never != 1 {
		t.Fatalf("总数/从未活跃应为 4/1，实际 %d/%d", total, never)
	}
	if today != 2 {
		t.Fatalf("今日活跃应为 2（在线的＋零点整），实际 %d", today)
	}
	if online < 1 {
		t.Fatalf("在线至少 1，实际 %d", online)
	}
	// 列表接口带三卡计数。
	req := httptest.NewRequest("GET", "/api/v1/subscriptions/users", nil)
	rec := httptest.NewRecorder()
	s.handleSubUsersList(rec, req)
	var resp struct {
		OnlineCount      int `json:"online_count"`
		TotalUsers       int `json:"total_users"`
		TodayActiveCount int `json:"today_active_count"`
		NeverActiveCount int `json:"never_active_count"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析列表响应失败：%v（%s）", err, rec.Body.String())
	}
	if resp.TotalUsers != 4 || resp.TodayActiveCount != 2 || resp.NeverActiveCount != 1 {
		t.Fatalf("列表三卡计数不对：%+v", resp)
	}
}
