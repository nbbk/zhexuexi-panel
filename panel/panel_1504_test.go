package main

// 面板 1.4.104：在线用户统计＋离线时长（第一档）。
//
//   - agent 上报/推送/中转采样的流量增量 >0 时刷新订阅的最近
//     活跃时间（user_traffic.json 的 last_active_at），重启不丢。
//   - 在线 = 最近 5 分钟内有增量；离线时长人话；从未活跃单独标。
//   - 用户列表接口带 last_active_at/online/online_count/
//     total_users/server_now；总览 status 带 online_users/
//     total_users，首页卡与表格同一口径。

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestVersion1504(t *testing.T) {
	if Version != "1.4.109" {
		t.Fatalf("Version 应为 1.4.109，实际 %q", Version)
	}
	vb, err := os.ReadFile("VERSION")
	if err != nil {
		t.Fatalf("读 VERSION 失败：%v", err)
	}
	if strings.TrimSpace(string(vb)) != "1.4.109" {
		t.Fatalf("VERSION 文件应为 1.4.109，实际 %q", strings.TrimSpace(string(vb)))
	}
}

func TestChangelog1504(t *testing.T) {
	b, err := os.ReadFile("../CHANGELOG.md")
	if err != nil {
		t.Fatalf("读 CHANGELOG 失败：%v", err)
	}
	s := string(b)
	if !strings.Contains(s, "### v1.4.104") {
		t.Fatal("CHANGELOG.md 里应有 ### v1.4.104 一节")
	}
	if strings.Index(s, "### v1.4.104") > strings.Index(s, "### v1.4.103") {
		t.Fatal("CHANGELOG.md 里 v1.4.104 一节应在 v1.4.103 之上（置顶）")
	}
	sec := s[strings.Index(s, "### v1.4.104"):]
	if i := strings.Index(sec[10:], "\n### v"); i >= 0 {
		sec = sec[:10+i]
	}
	for _, want := range []string{"在线", "离线", "最近活跃"} {
		if !strings.Contains(sec, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.104 一节应提到：%s", want)
		}
	}
	sec103 := s[strings.Index(s, "### v1.4.103"):]
	if i := strings.Index(sec103[10:], "\n### v"); i >= 0 {
		sec103 = sec103[:10+i]
	}
	for _, want := range []string{"弹窗选", "新建", "radio"} {
		if !strings.Contains(sec103, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.103 一节应仍提到：%s", want)
		}
	}
}

func TestTutorial1504(t *testing.T) {
	tut, err := os.ReadFile("../TUTORIAL.md")
	if err != nil {
		t.Fatalf("读 TUTORIAL.md 失败：%v", err)
	}
	s := string(tut)
	if !strings.Contains(s, "面板版本现状以 **1.4.109** 为准") {
		t.Fatal("TUTORIAL.md 版本现状句应是 1.4.109")
	}
	for _, want := range []string{"在线状态与离线时长（1.4.104 起，1.4.105 独立成页）", "最近 5 分钟内有流量算在线", "从未活跃"} {
		if !strings.Contains(s, want) {
			t.Fatalf("TUTORIAL.md 应提到：%s", want)
		}
	}
	ih, err := os.ReadFile("web/index.html")
	if err != nil {
		t.Fatalf("读 index.html 失败：%v", err)
	}
	html := string(ih)
	for _, want := range []string{"在线状态与离线时长（1.4.104 起，1.4.105 独立成页）", `id="online-stats-filter"`, `id="online-stats-sort"`, `data-info="h205"`} {
		if !strings.Contains(html, want) {
			t.Fatalf("index.html 缺 1.4.109：%s", want)
		}
	}
	aj, err := os.ReadFile("web/app.js")
	if err != nil {
		t.Fatalf("读 app.js 失败：%v", err)
	}
	js := string(aj)
	for _, want := range []string{"subUserOnlineCell", "fmtOfflineDur", "online-first", `"h205"`} {
		if !strings.Contains(js, want) {
			t.Fatalf("app.js 缺 1.4.109 前端：%s", want)
		}
	}
}

// TestOnlineMark1504 三条记账链增量 >0 都刷新活跃；零增量不刷新；
// 计数回退（中转采样）不误判；倍率折算归零仍算活跃。
func TestOnlineMark1504(t *testing.T) {
	dir := t.TempDir()
	st := newUserTrafficStore(filepath.Join(dir, "user_traffic.json"))
	key := "subuser:su-aaaaaaaaaaaa"
	if st.lastActiveOf(key) != 0 {
		t.Fatal("新用户应从未活跃")
	}
	st.addBackendDelta(key, 1, "reality-443", 0, 0)
	if st.lastActiveOf(key) != 0 {
		t.Fatal("零增量不应刷新活跃")
	}
	before := time.Now().Unix()
	st.addBackendDelta(key, 1, "reality-443", 10, 20)
	if got := st.lastActiveOf(key); got < before || got > time.Now().Unix() {
		t.Fatalf("后端增量应刷新活跃到现在，实际 %d", got)
	}
	// 老 agent 推送链。
	key2 := "subuser:su-bbbbbbbbbbbb"
	st.addAgentDelta(key2, 0, 0, 0)
	if st.lastActiveOf(key2) != 0 {
		t.Fatal("零增量推送不应刷新活跃")
	}
	st.addAgentDelta(key2, 5, 0, 0)
	if st.lastActiveOf(key2) == 0 {
		t.Fatal("推送增量应刷新活跃")
	}
	// generic 节点总量不记活跃。
	st.addAgentDelta(nodeAgentGenericUserID, 100, 100, 0)
	if st.lastActiveOf(nodeAgentGenericUserID) != 0 {
		t.Fatal("generic 不应记活跃")
	}
	// 中转采样链：首见有流量算活跃；计数回退那轮不误判。
	key3 := "subuser:su-cccccccccccc"
	st.addDeltaScaled(key3, map[string][2]int64{"tcp:30001": {100, 200}}, nil)
	first := st.lastActiveOf(key3)
	if first == 0 {
		t.Fatal("采样首见有流量应算活跃")
	}
	st.mu.Lock()
	st.data[key3].LastActiveAt = first - 1000
	st.mu.Unlock()
	st.addDeltaScaled(key3, map[string][2]int64{"tcp:30001": {10, 20}}, nil) // 计数回退
	if got := st.lastActiveOf(key3); got != first-1000 {
		t.Fatalf("计数回退不应刷新活跃，实际 %d", got)
	}
	// 倍率折算归零（增量 2 字节 × 0.1 → 0）仍算活跃。
	key4 := "subuser:su-dddddddddddd"
	st.addDeltaScaled(key4, map[string][2]int64{"tcp:30002": {1, 1}}, map[string]float64{"tcp:30002": 0.1})
	if st.lastActiveOf(key4) == 0 {
		t.Fatal("倍率折算归零但原始增量 >0 应算活跃")
	}
	// markActiveBatch：原始增量口径、去重、generic 跳过。
	at := time.Now().Add(-time.Minute)
	st.markActiveBatch([]string{key, key, "", nodeAgentGenericUserID}, at)
	if got := st.lastActiveOf(key); got != at.Unix() {
		t.Fatalf("markActiveBatch 应刷新到指定时刻，实际 %d", got)
	}
}

// TestOnlineWindow1504 5 分钟边界与离线文案。
func TestOnlineWindow1504(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	if userOnlineAt(0, now) {
		t.Fatal("从未活跃不在线")
	}
	if !userOnlineAt(now.Unix()-300, now) {
		t.Fatal("正好 5 分钟前应在线")
	}
	if userOnlineAt(now.Unix()-301, now) {
		t.Fatal("超过 5 分钟应离线")
	}
	cases := []struct {
		ago  int64
		want string
	}{
		{0, "从未活跃"},
		{60, "在线"},
		{25 * 60, "离线 25 分钟"},
		{3 * 3600, "离线 3 小时"},
		{2 * 86400, "离线 2 天"},
	}
	for _, c := range cases {
		at := int64(0)
		if c.ago > 0 {
			at = now.Unix() - c.ago
		}
		if got := offlineDurationText(at, now); got != c.want {
			t.Fatalf("ago=%d 文案应为 %q，实际 %q", c.ago, c.want, got)
		}
	}
}

// TestOnlinePersist1504 活跃时间落盘，重启（重新 load）不丢。
func TestOnlinePersist1504(t *testing.T) {
	path := filepath.Join(t.TempDir(), "user_traffic.json")
	st := newUserTrafficStore(path)
	key := "subuser:su-eeeeeeeeeeee"
	at := time.Now().Add(-2 * time.Hour)
	st.markActiveBatch([]string{key}, at)
	st2 := newUserTrafficStore(path)
	st2.load()
	if got := st2.lastActiveOf(key); got != at.Unix() {
		t.Fatalf("重启后活跃时间应保留 %d，实际 %d", at.Unix(), got)
	}
}

// TestOnlineCountsAndList1504 在线人数统计与用户列表接口字段。
func TestOnlineCountsAndList1504(t *testing.T) {
	t.Setenv("PANEL_INITIAL_PASSWORD", "test-password-1504")
	s, err := newServer(Env{PanelHome: t.TempDir(), RealmDir: t.TempDir(), KitDir: t.TempDir(), Port: 11111})
	if err != nil {
		t.Fatalf("newServer: %v", err)
	}
	s.cfg.SubUsers = []SubUser{
		{ID: "su-111111111111", Name: "在线的"},
		{ID: "su-222222222222", Name: "离线的"},
		{ID: "su-333333333333", Name: "没用过的"},
	}
	now := time.Now()
	s.userTraffic.markActiveBatch([]string{"subuser:su-111111111111"}, now.Add(-time.Minute))
	s.userTraffic.markActiveBatch([]string{"subuser:su-222222222222"}, now.Add(-3*time.Hour))
	online, total, _, _ := s.onlineStatsCounts(now) // v1.4.109：onlineUserCounts 随总览在线卡撤除删除
	if online != 1 || total != 3 {
		t.Fatalf("在线/总数应为 1/3，实际 %d/%d", online, total)
	}
	// 列表接口。
	req := httptest.NewRequest("GET", "/api/v1/subscriptions/users", nil)
	rec := httptest.NewRecorder()
	s.handleSubUsersList(rec, req)
	var resp struct {
		OK    bool `json:"ok"`
		Users []struct {
			ID           string `json:"id"`
			LastActiveAt int64  `json:"last_active_at"`
			Online       bool   `json:"online"`
		} `json:"users"`
		OnlineCount int   `json:"online_count"`
		TotalUsers  int   `json:"total_users"`
		ServerNow   int64 `json:"server_now"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析列表响应失败：%v（%s）", err, rec.Body.String())
	}
	if resp.OnlineCount != 1 || resp.TotalUsers != 3 || resp.ServerNow == 0 {
		t.Fatalf("列表汇总不对：%+v", resp)
	}
	byID := map[string]bool{}
	for _, u := range resp.Users {
		byID[u.ID] = u.Online
	}
	if !byID["su-111111111111"] || byID["su-222222222222"] || byID["su-333333333333"] {
		t.Fatalf("每人在线判定不对：%v", byID)
	}
}
