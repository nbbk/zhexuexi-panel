package main

// 面板 1.4.108：第三方连接统计（节点上报连接来源）。
//
//   - 上报带 connections 正常登记；不带（老 agent）照常。
//   - connections 畸形整段丢弃，流量字段解码不受影响。
//   - 中转机 IP 标 via_relay 不查城市；普通 IP 查城市。
//   - 30 天过期清理、每用户 50 条上限。
//   - 用户列表接口带 connections 与 online_connections，
//     与心跳 devices 互不影响。

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestVersion1508(t *testing.T) {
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

func TestChangelog1508(t *testing.T) {
	b, err := os.ReadFile("../CHANGELOG.md")
	if err != nil {
		t.Fatalf("读 CHANGELOG 失败：%v", err)
	}
	s := string(b)
	if !strings.Contains(s, "### v1.4.108") {
		t.Fatal("CHANGELOG.md 里应有 ### v1.4.108 一节")
	}
	if strings.Index(s, "### v1.4.108") > strings.Index(s, "### v1.4.107") {
		t.Fatal("CHANGELOG.md 里 v1.4.108 一节应在 v1.4.107 之上（置顶）")
	}
	sec := s[strings.Index(s, "### v1.4.108"):]
	if i := strings.Index(sec[10:], "\n### v"); i >= 0 {
		sec = sec[:10+i]
	}
	for _, want := range []string{"第三方连接", "连接来源", "经中转"} {
		if !strings.Contains(sec, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.108 一节应提到：%s", want)
		}
	}
	tb, err := os.ReadFile("../TUTORIAL.md")
	if err != nil {
		t.Fatalf("读 TUTORIAL 失败：%v", err)
	}
	if !strings.Contains(string(tb), "面板版本现状以 **1.4.113** 为准") {
		t.Fatal("TUTORIAL.md 版本现状句应是 1.4.113")
	}
	if !strings.Contains(string(tb), "第三方连接（1.4.108 起，1.4.109 中转入口采集）") {
		t.Fatal("TUTORIAL.md 应有第三方连接说明")
	}
}

func newConnTestServer(t *testing.T) *Server {
	t.Helper()
	t.Setenv("PANEL_INITIAL_PASSWORD", "test-password-1508")
	s, err := newServer(Env{PanelHome: t.TempDir(), RealmDir: t.TempDir(), KitDir: t.TempDir(), Port: 11111})
	if err != nil {
		t.Fatalf("newServer: %v", err)
	}
	s.cfg.SubUsers = []SubUser{
		{ID: "su-aaaaaaaaaaaa", Name: "甲", Username: "usera"},
		{ID: "su-bbbbbbbbbbbb", Name: "乙", Username: "userb"},
	}
	return s
}

func TestConnIngest1508(t *testing.T) {
	s := newConnTestServer(t)
	node := &BackendNode{ID: 7, Name: "节点甲"}
	now := time.Now()
	raw := json.RawMessage(`[
		{"user_key":"subuser:su-aaaaaaaaaaaa","source_ip":"114.114.114.114","protocol":"VLESS","inbound_tag":"reality-443"},
		{"user_key":"subuser:su-aaaaaaaaaaaa","source_ip":"2001:db8::1","protocol":"hysteria2","inbound_tag":"hy2-443"},
		{"user_key":"subuser:su-不存在","source_ip":"8.8.8.8","protocol":"vless"},
		{"user_key":"subuser:su-bbbbbbbbbbbb","source_ip":"不是IP","protocol":"vless"}
	]`)
	if n := s.ingestNodeConnections(raw, node, now); n != 2 {
		t.Fatalf("应登记 2 条，实际 %d", n)
	}
	conns := s.conns.connsOf("subuser:su-aaaaaaaaaaaa", now)
	if len(conns) != 2 {
		t.Fatalf("甲应有 2 条连接来源，实际 %d", len(conns))
	}
	var v4 *userConnRec
	for i := range conns {
		if conns[i].IP == "114.114.114.114" {
			v4 = &conns[i]
		}
		if conns[i].NodeName != "节点甲" || conns[i].ViaRelay {
			t.Fatalf("节点名/via_relay 不对：%+v", conns[i])
		}
	}
	if v4 == nil || v4.Protocol != "vless" || v4.City == "" || v4.City == "未知" {
		t.Fatalf("IPv4 来源应查到城市且协议归一小写：%+v", v4)
	}
	// 重复上报同一来源只刷新不新增。
	if n := s.ingestNodeConnections(raw, node, now.Add(time.Minute)); n != 2 {
		t.Fatalf("重复上报应登记 2 条，实际 %d", n)
	}
	if got := len(s.conns.connsOf("subuser:su-aaaaaaaaaaaa", now)); got != 2 {
		t.Fatalf("重复上报后仍应 2 条，实际 %d", got)
	}
	if got := s.conns.onlineConnCount(now.Add(time.Minute)); got != 2 {
		t.Fatalf("在线连接来源应 2，实际 %d", got)
	}
}

func TestConnMalformedDegrade1508(t *testing.T) {
	s := newConnTestServer(t)
	node := &BackendNode{ID: 7, Name: "节点甲"}
	now := time.Now()
	// 畸形 connections（类型不对）整段丢弃。
	if n := s.ingestNodeConnections(json.RawMessage(`"oops"`), node, now); n != 0 {
		t.Fatalf("畸形字段应丢弃，实际登记 %d", n)
	}
	if n := s.ingestNodeConnections(json.RawMessage(`[{"user_key":123}]`), node, now); n != 0 {
		t.Fatalf("条目类型畸形应丢弃，实际登记 %d", n)
	}
	// 整包解码：connections 畸形不拖垮流量字段（RawMessage 口径）。
	body := `{"node_id":7,"window_start":100,"window_end":160,"users":[{"user_key":"subuser:su-aaaaaaaaaaaa","up":10,"down":20,"inbound_tag":"reality-443"}],"connections":"oops"}`
	req := httptest.NewRequest("POST", "/api/v1/node/traffic", strings.NewReader(body))
	var rep nodeTrafficReport
	if err := decodeJSON(req, &rep); err != nil {
		t.Fatalf("connections 畸形不应让整包解码失败：%v", err)
	}
	if len(rep.Users) != 1 || rep.Users[0].Up != 10 {
		t.Fatalf("流量字段应完整解码：%+v", rep.Users)
	}
	// 老 agent 不带 connections：字段为空，登记 0 条。
	body2 := `{"node_id":7,"window_start":100,"window_end":160,"users":[]}`
	req2 := httptest.NewRequest("POST", "/api/v1/node/traffic", strings.NewReader(body2))
	var rep2 nodeTrafficReport
	if err := decodeJSON(req2, &rep2); err != nil {
		t.Fatalf("老 agent 上报解码失败：%v", err)
	}
	if n := s.ingestNodeConnections(rep2.Connections, node, now); n != 0 {
		t.Fatalf("无字段应登记 0 条，实际 %d", n)
	}
}

func TestConnViaRelay1508(t *testing.T) {
	s := newConnTestServer(t)
	// 登记一台远程面板（中转机），地址为 IP 字面量。
	s.cfg.Remotes = []RemotePanel{{ID: "r1", Name: "中转甲", BaseURL: "https://203.0.113.9:11111"}}
	node := &BackendNode{ID: 7, Name: "节点甲"}
	now := time.Now()
	raw := json.RawMessage(`[{"user_key":"subuser:su-aaaaaaaaaaaa","source_ip":"203.0.113.9","protocol":"vless","inbound_tag":"reality-443-中转专用"}]`)
	if n := s.ingestNodeConnections(raw, node, now); n != 1 {
		t.Fatalf("应登记 1 条，实际 %d", n)
	}
	conns := s.conns.connsOf("subuser:su-aaaaaaaaaaaa", now)
	if len(conns) != 1 || !conns[0].ViaRelay || conns[0].City != "" {
		t.Fatalf("中转来源应标 via_relay 且不查城市：%+v", conns)
	}
}

func TestConnExpiryAndCap1508(t *testing.T) {
	s := newConnTestServer(t)
	node := &BackendNode{ID: 7, Name: "节点甲"}
	now := time.Now()
	// 31 天前的记录读取时清掉。
	old := now.Add(-31 * 24 * time.Hour)
	raw := json.RawMessage(`[{"user_key":"subuser:su-aaaaaaaaaaaa","source_ip":"114.114.114.114","protocol":"vless"}]`)
	s.ingestNodeConnections(raw, node, old)
	if got := len(s.conns.connsOf("subuser:su-aaaaaaaaaaaa", now)); got != 0 {
		t.Fatalf("过期记录应清理，实际剩 %d", got)
	}
	// 上限 50：灌 55 个不同 IP 只留 50。
	entries := make([]map[string]string, 0, 55)
	for i := 0; i < 55; i++ {
		entries = append(entries, map[string]string{
			"user_key":  "subuser:su-aaaaaaaaaaaa",
			"source_ip": "198.51.100." + strings.TrimSpace(strings.Repeat("", 0)) + itoa1508(i+1),
			"protocol":  "vless",
		})
	}
	b, _ := json.Marshal(entries)
	s.ingestNodeConnections(b, node, now)
	if got := len(s.conns.connsOf("subuser:su-aaaaaaaaaaaa", now)); got != connMaxPerUser {
		t.Fatalf("应钳到上限 %d，实际 %d", connMaxPerUser, got)
	}
}

func itoa1508(i int) string {
	if i < 10 {
		return string(rune('0' + i))
	}
	return string(rune('0'+i/10)) + string(rune('0'+i%10))
}

func TestConnListAPI1508(t *testing.T) {
	s := newConnTestServer(t)
	node := &BackendNode{ID: 7, Name: "节点甲"}
	now := time.Now()
	s.ingestNodeConnections(json.RawMessage(`[{"user_key":"subuser:su-aaaaaaaaaaaa","source_ip":"114.114.114.114","protocol":"vless","inbound_tag":"reality-443"}]`), node, now)
	// 心跳设备区不受连接统计影响：甲同时有一台设备。
	s.devices.heartbeat("su-aaaaaaaaaaaa", &userDeviceRec{DeviceID: "dev-1508-01", Platform: "android_phone", LastIP: "114.114.114.114"}, now)
	req := httptest.NewRequest("GET", "/api/v1/subscriptions/users", nil)
	rec := httptest.NewRecorder()
	s.handleSubUsersList(rec, req)
	if rec.Code != 200 {
		t.Fatalf("列表接口应 200，实际 %d：%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Users []struct {
			ID          string          `json:"id"`
			Devices     []userDeviceRec `json:"devices"`
			Connections []userConnRec   `json:"connections"`
		} `json:"users"`
		OnlineDevices     int `json:"online_devices"`
		OnlineConnections int `json:"online_connections"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解列表响应失败：%v", err)
	}
	if resp.OnlineConnections != 1 || resp.OnlineDevices != 1 {
		t.Fatalf("在线连接/设备总数应各 1，实际 %d/%d", resp.OnlineConnections, resp.OnlineDevices)
	}
	for _, u := range resp.Users {
		if u.ID == "su-aaaaaaaaaaaa" {
			if len(u.Connections) != 1 || len(u.Devices) != 1 {
				t.Fatalf("甲应各有 1 条连接与设备，实际 %d/%d", len(u.Connections), len(u.Devices))
			}
		}
		if u.ID == "su-bbbbbbbbbbbb" && (len(u.Connections) != 0 || len(u.Devices) != 0) {
			t.Fatal("乙不应有连接或设备记录")
		}
	}
}
