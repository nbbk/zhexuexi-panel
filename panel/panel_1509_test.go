package main

// 面板 1.4.109：中转入口连接来源采集＋IP 解析/中转识别修正
// ＋总览/看板在线卡撤除＋两区汇总列带城市（前端在 jsdom）。
//
//   - conntrack/ss 解析（TCP/UDP/IPv6/无关端口/残留状态过滤）。
//   - 按人转发端口直接归属；共享路由唯一候选归属、多/零候选
//     与匹配不到节点入站存未归属，不记错人。
//   - 合并展示隐藏节点侧经中转、采集未覆盖退回显示。
//   - 采集失败/缓存过期降级；central/status 带与不带
//     relay_connections、machine_ip 下发与中转识别。
//   - IP 区域串解析（内置库实测格式＋旧格式＋境外）与存量自愈。
//   - 总览/看板在线卡不存在、接口字段清理；两区互不影响。

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestVersion1509(t *testing.T) {
	if Version != "1.4.112" {
		t.Fatalf("Version 应为 1.4.112，实际 %q", Version)
	}
	vb, err := os.ReadFile("VERSION")
	if err != nil {
		t.Fatalf("读 VERSION 失败：%v", err)
	}
	if strings.TrimSpace(string(vb)) != "1.4.112" {
		t.Fatalf("VERSION 文件应为 1.4.112，实际 %q", strings.TrimSpace(string(vb)))
	}
}

func TestChangelog1509(t *testing.T) {
	b, err := os.ReadFile("../CHANGELOG.md")
	if err != nil {
		t.Fatalf("读 CHANGELOG 失败：%v", err)
	}
	s := string(b)
	if !strings.Contains(s, "### v1.4.109") {
		t.Fatal("CHANGELOG.md 里应有 ### v1.4.109 一节")
	}
	if strings.Index(s, "### v1.4.109") > strings.Index(s, "### v1.4.108") {
		t.Fatal("CHANGELOG.md 里 v1.4.109 一节应在 v1.4.108 之上（置顶）")
	}
	sec := s[strings.Index(s, "### v1.4.109"):]
	if i := strings.Index(sec[10:], "\n### v"); i >= 0 {
		sec = sec[:10+i]
	}
	for _, want := range []string{"中转入口", "未归属", "经中转", "当前在线用户"} {
		if !strings.Contains(sec, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.109 一节应提到：%s", want)
		}
	}
	tb, err := os.ReadFile("../TUTORIAL.md")
	if err != nil {
		t.Fatalf("读 TUTORIAL 失败：%v", err)
	}
	if !strings.Contains(string(tb), "面板版本现状以 **1.4.112** 为准") {
		t.Fatal("TUTORIAL.md 版本现状句应是 1.4.112")
	}
	for _, want := range []string{"第三方连接（1.4.108 起，1.4.109 中转入口采集）", "未归属清单", "安卓手机 · 广州"} {
		if !strings.Contains(string(tb), want) {
			t.Fatalf("TUTORIAL.md 应有：%s", want)
		}
	}
	if strings.Contains(string(tb), "都有「当前在线用户」卡片") {
		t.Fatal("TUTORIAL.md 不应再写总览/看板在线卡")
	}
	ih, err := os.ReadFile("web/index.html")
	if err != nil {
		t.Fatalf("读 index.html 失败：%v", err)
	}
	for _, want := range []string{"1.4.109 中转入口采集", "未归属清单"} {
		if !strings.Contains(string(ih), want) {
			t.Fatalf("index.html 教程应有：%s", want)
		}
	}
	if strings.Contains(string(ih), "都有「当前在线用户」卡片") {
		t.Fatal("index.html 教程不应再写总览/看板在线卡")
	}
	aj, err := os.ReadFile("web/app.js")
	if err != nil {
		t.Fatalf("读 app.js 失败：%v", err)
	}
	js := string(aj)
	for _, want := range []string{"relayUnattributedHtml", "relay_unattributed", "（经中转）", "未知来源", "中转入口来源（多人同时经中转，未归属到人）"} {
		if !strings.Contains(js, want) {
			t.Fatalf("app.js 缺 1.4.111 前端：%s", want)
		}
	}
	for _, gone := range []string{"overview-online-users", "dash-online-users"} {
		if strings.Contains(js, gone) {
			t.Fatalf("app.js 不应再有在线卡：%s", gone)
		}
	}
}

// TestIPRegionParse1509 区域串解析：内置库实测格式
// 国家|省份|城市|ISP|国家代码、旧格式 国家|区域|省份|城市|ISP、
// 城市为 0 退省份、境外格式。
func TestIPRegionParse1509(t *testing.T) {
	cases := []struct{ region, city, isp string }{
		{"中国|广东省|广州市|电信|CN", "广州", "电信"},
		{"中国|浙江省|杭州市|阿里|CN", "杭州", "阿里"},
		{"中国|广东省|0|电信|CN", "广东省", "电信"},
		{"中国|0|广东省|广州市|电信", "广州", "电信"},
		{"中国|0|广东省|0|移动", "广东省", "移动"},
		{"United States|California|Mountain View|Google LLC|US", "Mountain View", "Google LLC"},
		{"United States|Washington, D.C.|0|Cogent Communications|US", "Washington, D.C.", "Cogent Communications"},
		{"Australia|Queensland|Brisbane|0|AU", "Brisbane", ""},
	}
	for _, c := range cases {
		city, isp := parseIPRegion(c.region)
		if city != c.city || isp != c.isp {
			t.Fatalf("parseIPRegion(%q) = %q/%q，应 %q/%q", c.region, city, isp, c.city, c.isp)
		}
	}
	// 内置库实查：不再出现 city=运营商、isp=CN 的错位。
	s := newConnTestServer(t)
	if city, isp := s.ipLocation("202.96.128.86"); city != "广州" || isp != "电信" {
		t.Fatalf("ipLocation(202.96.128.86) = %q/%q，应 广州/电信", city, isp)
	}
	if city, isp := s.ipLocation("154.37.217.135"); city == "Cogent Communications" || isp == "US" {
		t.Fatalf("境外 IP 定位错位：%q/%q", city, isp)
	}
}

func relayTargets1509() []relayListenTarget {
	return []relayListenTarget{
		{port: 30004, remoteAddr: "203.0.113.7", remotePort: 17691, proto: "tcp"},
		{port: 30005, remoteAddr: "203.0.113.7", remotePort: 16195, proto: "udp"},
		{port: 31001, userKey: "subuser:su-aaaaaaaaaaaa", remoteAddr: "203.0.113.7"},
	}
}

func TestConntrackParse1509(t *testing.T) {
	now := time.Now()
	data := []byte(strings.Join([]string{
		"ipv4 2 tcp 6 431999 ESTABLISHED src=202.96.128.86 dst=198.51.100.9 sport=12345 dport=30004 packets=10 bytes=1000 src=198.51.100.9 dst=202.96.128.86 sport=30004 dport=12345 packets=9 bytes=900 [ASSURED] mark=0 use=2",
		"ipv4 2 tcp 6 60 TIME_WAIT src=1.2.3.4 dst=198.51.100.9 sport=12346 dport=30004 packets=1 bytes=60 src=198.51.100.9 dst=1.2.3.4 sport=30004 dport=12346 [ASSURED] mark=0 use=1",
		"ipv4 2 udp 17 29 src=8.8.8.8 dst=198.51.100.9 sport=53000 dport=30005 packets=5 bytes=500 src=198.51.100.9 dst=8.8.8.8 sport=30005 dport=53000 packets=5 bytes=500 [ASSURED] mark=0 use=2",
		"ipv4 2 udp 17 29 src=9.9.9.9 dst=198.51.100.9 sport=53001 dport=30005 packets=1 bytes=60 [UNREPLIED] src=198.51.100.9 dst=9.9.9.9 sport=30005 dport=53001 packets=0 bytes=0 mark=0 use=1",
		"ipv6 10 tcp 6 431999 ESTABLISHED src=2001:db8::5 dst=2001:db8::9 sport=12347 dport=31001 packets=3 bytes=300 src=2001:db8::9 dst=2001:db8::5 sport=31001 dport=12347 [ASSURED] mark=0 use=2",
		"ipv4 2 tcp 6 431999 ESTABLISHED src=5.6.7.8 dst=198.51.100.9 sport=12348 dport=22 packets=3 bytes=300 src=198.51.100.9 dst=5.6.7.8 sport=22 dport=12348 [ASSURED] mark=0 use=2",
		"ipv4 2 tcp 6 431999 ESTABLISHED src=127.0.0.1 dst=127.0.0.1 sport=12349 dport=30004 packets=3 bytes=300 src=127.0.0.1 dst=127.0.0.1 sport=30004 dport=12349 [ASSURED] mark=0 use=2",
		"ipv4 2 tcp 6 431999 ESTABLISHED src=202.96.128.86 dst=198.51.100.9 sport=12350 dport=30004 packets=3 bytes=300 src=198.51.100.9 dst=202.96.128.86 sport=30004 dport=12350 [ASSURED] mark=0 use=2",
	}, "\n"))
	got := parseConntrack(data, relayTargets1509(), now)
	if len(got) != 3 {
		t.Fatalf("应采到 3 条（去重后），实际 %d：%+v", len(got), got)
	}
	byPort := map[int]relayConnEntry{}
	for _, e := range got {
		byPort[e.ListenPort] = e
		if e.LastSeen != now.Unix() {
			t.Fatalf("last_seen 应为采集时刻：%+v", e)
		}
	}
	if e := byPort[30004]; e.SourceIP != "202.96.128.86" || e.Proto != "tcp" || e.RemotePort != 17691 || e.UserKey != "" {
		t.Fatalf("30004 条目不对：%+v", e)
	}
	if e := byPort[30005]; e.SourceIP != "8.8.8.8" || e.Proto != "udp" {
		t.Fatalf("30005 条目不对：%+v", e)
	}
	if e := byPort[31001]; e.SourceIP != "2001:db8::5" || e.UserKey != "subuser:su-aaaaaaaaaaaa" || e.RemotePort != 0 {
		t.Fatalf("31001 按人转发条目不对：%+v", e)
	}
}

func TestSSParse1509(t *testing.T) {
	now := time.Now()
	data := []byte(strings.Join([]string{
		"Netid State  Recv-Q Send-Q Local Address:Port  Peer Address:Port Process",
		"tcp   ESTAB  0      0      198.51.100.9:30004  202.96.128.86:12345",
		"tcp   TIME-WAIT 0   0      198.51.100.9:30004  1.2.3.4:12346",
		"udp   ESTAB  0      0      *:30005             8.8.8.8:53000",
		"udp   UNCONN 0      0      *:30005             *:*",
		"tcp   ESTAB  0      0      [::]:31001          [2001:db8::5]:12347",
		"tcp   ESTAB  0      0      198.51.100.9:22     5.6.7.8:12348",
	}, "\n"))
	got := parseSSOutput(data, relayTargets1509(), now)
	if len(got) != 3 {
		t.Fatalf("ss 应采到 3 条，实际 %d：%+v", len(got), got)
	}
}

// seedRelayNode1509 登记节点甲（两个中转专用入站）。
func seedRelayNode1509(s *Server) {
	s.nodes.data.Nodes = []*BackendNode{{
		ID: 7, Name: "节点甲", Address: "203.0.113.7",
		Inbounds: []NodeInbound{
			{InboundTag: "reality-443-中转专用", Protocol: "vless", Port: 17691},
			{InboundTag: "hy2-443-中转专用", Protocol: "hysteria2", Port: 16195},
		},
	}}
}

// seedViaRelay1509 给用户种一条节点侧经中转记录（候选判定用）。
func seedViaRelay1509(s *Server, userKey string, now time.Time) {
	s.conns.recordBatch([]connIngestEntry{{userKey: userKey, rec: &userConnRec{
		IP: "198.51.100.9", Protocol: "vless", InboundTag: "reality-443-中转专用",
		NodeID: 7, NodeName: "节点甲", ViaRelay: true,
	}}}, now)
}

func relayRaw1509(entries []relayConnEntry) json.RawMessage {
	b, _ := json.Marshal(entries)
	return b
}

func TestRelayIngestUserForward1509(t *testing.T) {
	s := newConnTestServer(t)
	seedRelayNode1509(s)
	now := time.Now()
	n := s.ingestRelayConnections(relayRaw1509([]relayConnEntry{
		{UserKey: "subuser:su-aaaaaaaaaaaa", ListenPort: 31001, RemoteAddr: "203.0.113.7", Proto: "tcp", SourceIP: "202.96.128.86", LastSeen: now.Unix()},
		{UserKey: "subuser:su-不存在", ListenPort: 31001, Proto: "tcp", SourceIP: "8.8.8.8", LastSeen: now.Unix()},
		{UserKey: "subuser:su-aaaaaaaaaaaa", ListenPort: 31001, Proto: "tcp", SourceIP: "8.8.4.4", LastSeen: now.Add(-time.Hour).Unix()},
	}), now)
	if n != 1 {
		t.Fatalf("应入账 1 条（坏 user_key 与太旧丢弃），实际 %d", n)
	}
	conns := s.conns.connsOf("subuser:su-aaaaaaaaaaaa", now)
	if len(conns) != 1 || conns[0].Source != "relay" || !conns[0].ViaRelay || conns[0].RelayPort != 31001 ||
		conns[0].City != "广州" || conns[0].ISP != "电信" {
		t.Fatalf("按人转发归属记录不对：%+v", conns)
	}
	// 畸形整段忽略。
	if n := s.ingestRelayConnections(json.RawMessage(`"oops"`), now); n != 0 {
		t.Fatalf("畸形 relay_connections 应整段忽略，实际 %d", n)
	}
}

func TestRelayIngestSharedUnique1509(t *testing.T) {
	s := newConnTestServer(t)
	seedRelayNode1509(s)
	now := time.Now()
	seedViaRelay1509(s, "subuser:su-aaaaaaaaaaaa", now)
	n := s.ingestRelayConnections(relayRaw1509([]relayConnEntry{
		{ListenPort: 30004, RemoteAddr: "203.0.113.7", RemotePort: 17691, Proto: "tcp", SourceIP: "202.96.128.86", LastSeen: now.Unix()},
	}), now)
	if n != 1 {
		t.Fatalf("应入账 1 条，实际 %d", n)
	}
	conns := s.conns.connsOf("subuser:su-aaaaaaaaaaaa", now)
	if len(conns) != 2 {
		t.Fatalf("甲应有节点侧+中转采集 2 条，实际 %+v", conns)
	}
	// 合并展示：隐藏节点侧经中转，只剩真实来源一条。
	merged := s.conns.mergedConnsOf("subuser:su-aaaaaaaaaaaa", now)
	if len(merged) != 1 || merged[0].Source != "relay" || merged[0].City != "广州" || merged[0].Protocol != "vless" || merged[0].NodeName != "节点甲" {
		t.Fatalf("合并展示不对：%+v", merged)
	}
	if got := s.conns.onlineConnCount(now); got != 1 {
		t.Fatalf("在线连接来源按合并口径应 1，实际 %d", got)
	}
	if un := s.relayUnattributedList(now); len(un) != 0 {
		t.Fatalf("唯一候选不应进未归属：%+v", un)
	}
}

func TestRelayIngestSharedUnattributed1509(t *testing.T) {
	now := time.Now()
	entry := relayConnEntry{ListenPort: 30004, RemoteAddr: "203.0.113.7", RemotePort: 17691, Proto: "tcp", SourceIP: "202.96.128.86", LastSeen: now.Unix()}
	// 多候选：甲乙同时经同一路由 → 未归属，不记错人。
	s := newConnTestServer(t)
	seedRelayNode1509(s)
	seedViaRelay1509(s, "subuser:su-aaaaaaaaaaaa", now)
	seedViaRelay1509(s, "subuser:su-bbbbbbbbbbbb", now)
	if n := s.ingestRelayConnections(relayRaw1509([]relayConnEntry{entry}), now); n != 1 {
		t.Fatalf("应入账 1 条，实际 %d", n)
	}
	for _, key := range []string{"subuser:su-aaaaaaaaaaaa", "subuser:su-bbbbbbbbbbbb"} {
		for _, r := range s.conns.connsOf(key, now) {
			if r.Source == "relay" {
				t.Fatalf("多候选不应归属到 %s：%+v", key, r)
			}
		}
	}
	un := s.relayUnattributedList(now)
	if len(un) != 1 || un[0].IP != "202.96.128.86" || un[0].City != "广州" || un[0].ListenPort != 30004 || un[0].Proto != "vless" {
		t.Fatalf("未归属清单不对：%+v", un)
	}
	// 0 候选 → 未归属。
	s2 := newConnTestServer(t)
	seedRelayNode1509(s2)
	s2.ingestRelayConnections(relayRaw1509([]relayConnEntry{entry}), now)
	if un := s2.relayUnattributedList(now); len(un) != 1 {
		t.Fatalf("0 候选应进未归属：%+v", un)
	}
	// 匹配不到节点入站 → 未归属且保留 remote 信息。
	s3 := newConnTestServer(t)
	seedRelayNode1509(s3)
	seedViaRelay1509(s3, "subuser:su-aaaaaaaaaaaa", now)
	e2 := entry
	e2.RemoteAddr, e2.RemotePort = "203.0.113.99", 9999
	s3.ingestRelayConnections(relayRaw1509([]relayConnEntry{e2}), now)
	un3 := s3.relayUnattributedList(now)
	if len(un3) != 1 || un3[0].RemoteAddr != "203.0.113.99" || un3[0].RemotePort != 9999 || un3[0].Proto != "tcp" {
		t.Fatalf("匹配不到入站应未归属保留 remote：%+v", un3)
	}
}

func TestRelayMergedFallback1509(t *testing.T) {
	s := newConnTestServer(t)
	seedRelayNode1509(s)
	now := time.Now()
	seedViaRelay1509(s, "subuser:su-aaaaaaaaaaaa", now)
	// 无采集记录：节点侧经中转保留显示（退回）。
	if merged := s.conns.mergedConnsOf("subuser:su-aaaaaaaaaaaa", now); len(merged) != 1 || !merged[0].ViaRelay {
		t.Fatalf("退回显示应保留节点侧经中转：%+v", merged)
	}
	// 采集记录过期（>5 分钟）：同样退回，不隐藏。
	s.conns.recordBatch([]connIngestEntry{{userKey: "subuser:su-aaaaaaaaaaaa", lastSeen: now.Add(-10 * time.Minute).Unix(), rec: &userConnRec{
		IP: "202.96.128.86", Protocol: "vless", ViaRelay: true, Source: "relay", RelayPort: 30004, City: "广州",
	}}}, now)
	merged := s.conns.mergedConnsOf("subuser:su-aaaaaaaaaaaa", now)
	if len(merged) != 2 {
		t.Fatalf("采集过期应退回显示节点侧记录：%+v", merged)
	}
}

func TestRelayCollectDegrade1509(t *testing.T) {
	s := newConnTestServer(t)
	s.nodes.data.Routes = []BackendRelayRoute{
		{ListenAddr: "0.0.0.0:30004", RemoteAddr: "203.0.113.7", RemotePort: 17691, Proto: "tcp", Enabled: true},
		{ListenAddr: "0.0.0.0:30005", RemoteAddr: "203.0.113.7", RemotePort: 16195, Proto: "udp", Enabled: true},
	}
	now := time.Now()
	oldPath, oldSS := relayConntrackPath, relayRunSS
	t.Cleanup(func() { relayConntrackPath, relayRunSS = oldPath, oldSS })
	// conntrack 可读：采到并缓存。
	ct := filepath.Join(t.TempDir(), "nf_conntrack")
	os.WriteFile(ct, []byte("ipv4 2 tcp 6 431999 ESTABLISHED src=202.96.128.86 dst=198.51.100.9 sport=12345 dport=30004 packets=1 bytes=60 src=198.51.100.9 dst=202.96.128.86 sport=30004 dport=12345 [ASSURED] mark=0 use=2\n"), 0o644)
	relayConntrackPath = ct
	s.collectRelayConnections(now)
	entries, fresh := s.relayConnectionsSnapshot(now)
	if !fresh || len(entries) != 1 || entries[0].SourceIP != "202.96.128.86" {
		t.Fatalf("采集缓存不对：fresh=%v %+v", fresh, entries)
	}
	// conntrack 读不到、ss 也失败：留旧缓存不报错。
	relayConntrackPath = filepath.Join(t.TempDir(), "不存在")
	relayRunSS = func() ([]byte, error) { return nil, errors.New("no ss") }
	s.collectRelayConnections(now.Add(time.Minute))
	if entries, fresh := s.relayConnectionsSnapshot(now.Add(time.Minute)); !fresh || len(entries) != 1 {
		t.Fatalf("采集失败应留旧缓存：fresh=%v %+v", fresh, entries)
	}
	// 缓存超过 5 分钟：不下发。
	if _, fresh := s.relayConnectionsSnapshot(now.Add(6 * time.Minute)); fresh {
		t.Fatal("缓存过期不应下发")
	}
	// ss 降级可采。
	relayRunSS = func() ([]byte, error) {
		return []byte("tcp ESTAB 0 0 198.51.100.9:30004 8.8.8.8:12345\n"), nil
	}
	s.collectRelayConnections(now.Add(2 * time.Minute))
	if entries, fresh := s.relayConnectionsSnapshot(now.Add(2 * time.Minute)); !fresh || len(entries) != 1 || entries[0].SourceIP != "8.8.8.8" {
		t.Fatalf("ss 降级采集不对：fresh=%v %+v", fresh, entries)
	}
	// 无启用路由/按人转发：空转跳过（缓存不动）。
	s2 := newConnTestServer(t)
	s2.collectRelayConnections(now)
	if _, fresh := s2.relayConnectionsSnapshot(now); fresh {
		t.Fatal("无目标端口不应产生缓存")
	}
}

func TestCentralStatusRelayConns1509(t *testing.T) {
	s := newConnTestServer(t)
	now := time.Now()
	// 缓存新鲜：带 relay_connections 与 machine_ip。
	s.relayConnMu.Lock()
	s.relayConnCache = []relayConnEntry{{ListenPort: 30004, RemoteAddr: "203.0.113.7", RemotePort: 17691, Proto: "tcp", SourceIP: "202.96.128.86", LastSeen: now.Unix()}}
	s.relayConnAt = now
	s.relayConnMu.Unlock()
	rec := httptest.NewRecorder()
	s.handleCentralStatus(rec, httptest.NewRequest("GET", "/api/v1/central/status", nil))
	var resp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析 central/status 失败：%v", err)
	}
	if _, ok := resp["machine_ip"]; !ok {
		t.Fatalf("central/status 应带 machine_ip：%v", resp)
	}
	rc, ok := resp["relay_connections"].([]any)
	if !ok || len(rc) != 1 {
		t.Fatalf("central/status 应带 relay_connections：%v", resp["relay_connections"])
	}
	// 缓存过期：不带 relay_connections。
	s.relayConnMu.Lock()
	s.relayConnAt = now.Add(-10 * time.Minute)
	s.relayConnMu.Unlock()
	rec2 := httptest.NewRecorder()
	s.handleCentralStatus(rec2, httptest.NewRequest("GET", "/api/v1/central/status", nil))
	var resp2 map[string]any
	json.Unmarshal(rec2.Body.Bytes(), &resp2)
	if _, ok := resp2["relay_connections"]; ok {
		t.Fatal("缓存过期不应带 relay_connections")
	}
}

func TestFetchRemoteStatusRelay1509(t *testing.T) {
	s := newConnTestServer(t)
	seedRelayNode1509(s)
	now := time.Now()
	seedViaRelay1509(s, "subuser:su-aaaaaaaaaaaa", now)
	mk := func(body string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(body))
		}))
	}
	// 带 machine_ip + relay_connections：快照存 IP、入账归属甲。
	body := `{"ok":true,"panel_version":"1.4.109","realm":{"running":true},"relay_addr":"","machine_ip":"198.51.100.9","landings":[],"nodes":[],"relay_routes":[],"relay_connections":[{"listen_port":30004,"remote_addr":"203.0.113.7","remote_port":17691,"proto":"tcp","source_ip":"202.96.128.86","last_seen":` + int64Str1509(now.Unix()) + `}]}`
	srv2 := mk(body)
	defer srv2.Close()
	rem := RemotePanel{ID: "r1", Name: "中转甲", BaseURL: srv2.URL, Token: "tok"}
	snap, err := s.fetchRemoteStatus(rem)
	if err != nil {
		t.Fatalf("fetchRemoteStatus 失败：%v", err)
	}
	if snap.MachineIP != "198.51.100.9" {
		t.Fatalf("快照应存 machine_ip：%+v", snap)
	}
	// 域名登记的中转机靠 machine_ip 命中 relayIPSet。
	s.cfg.Remotes = []RemotePanel{{ID: "r1", Name: "中转甲", BaseURL: "https://relay.example.com:11111"}}
	s.centralMu.Lock()
	s.centralCache["r1"] = snap
	s.centralMu.Unlock()
	if !s.relayIPSet()["198.51.100.9"] {
		t.Fatal("relayIPSet 应含快照 machine_ip")
	}
	merged := s.conns.mergedConnsOf("subuser:su-aaaaaaaaaaaa", now)
	if len(merged) != 1 || merged[0].Source != "relay" || merged[0].City != "广州" {
		t.Fatalf("fetch 入账后合并展示不对：%+v", merged)
	}
	// 畸形 relay_connections：状态拉取照常、整段忽略。
	srv3 := mk(`{"ok":true,"panel_version":"1.4.109","realm":{"running":true},"landings":[],"relay_connections":"oops"}`)
	defer srv3.Close()
	if _, err := s.fetchRemoteStatus(RemotePanel{ID: "r2", BaseURL: srv3.URL, Token: "tok"}); err != nil {
		t.Fatalf("畸形 relay_connections 不应拖垮状态拉取：%v", err)
	}
	// 老远程面板不带新字段：照常。
	srv4 := mk(`{"ok":true,"panel_version":"1.4.108","realm":{"running":true},"landings":[]}`)
	defer srv4.Close()
	snap4, err := s.fetchRemoteStatus(RemotePanel{ID: "r3", BaseURL: srv4.URL, Token: "tok"})
	if err != nil || snap4.MachineIP != "" {
		t.Fatalf("老远程面板应照常：snap=%+v err=%v", snap4, err)
	}
}

func int64Str1509(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// TestHealStoredLocations1509 存量自愈：错位 city/isp 重算、
// 中转来源重判标 via_relay 清城市、relay 采集记录不清城市。
func TestHealStoredLocations1509(t *testing.T) {
	s := newConnTestServer(t)
	now := time.Now()
	// 设备存量错位（city=移动、isp=CN）。
	s.devices.heartbeat("su-aaaaaaaaaaaa", &userDeviceRec{
		DeviceID: "dev-1509-01", Platform: "android_phone",
		LastIP: "202.96.128.86", City: "移动", ISP: "CN",
	}, now)
	// 连接存量错位 + 中转机来源被当普通来源查了城市。
	s.conns.recordBatch([]connIngestEntry{
		{userKey: "subuser:su-aaaaaaaaaaaa", rec: &userConnRec{IP: "202.96.128.86", Protocol: "vless", NodeID: 7, City: "移动", ISP: "CN"}},
		{userKey: "subuser:su-aaaaaaaaaaaa", rec: &userConnRec{IP: "198.51.100.9", Protocol: "vless", InboundTag: "reality-443-中转专用", NodeID: 7, City: "Cogent Communications", ISP: "US"}},
		{userKey: "subuser:su-aaaaaaaaaaaa", rec: &userConnRec{IP: "114.114.114.114", Protocol: "vless", ViaRelay: true, Source: "relay", RelayPort: 30004, City: "南京", ISP: "南京新锋信息"}},
	}, now)
	// 域名登记 + machine_ip 快照。
	s.cfg.Remotes = []RemotePanel{{ID: "r1", Name: "中转甲", BaseURL: "https://relay.example.com:11111"}}
	s.centralMu.Lock()
	s.centralCache["r1"] = &RemoteStatusSnapshot{ID: "r1", MachineIP: "198.51.100.9"}
	s.centralMu.Unlock()
	s.healStoredLocations()
	devs := s.devices.devicesOf("su-aaaaaaaaaaaa", now)
	if len(devs) != 1 || devs[0].City != "广州" || devs[0].ISP != "电信" {
		t.Fatalf("设备存量应自愈为 广州/电信：%+v", devs)
	}
	byIP := map[string]userConnRec{}
	for _, r := range s.conns.connsOf("subuser:su-aaaaaaaaaaaa", now) {
		byIP[r.IP] = r
	}
	if r := byIP["202.96.128.86"]; r.City != "广州" || r.ISP != "电信" || r.ViaRelay {
		t.Fatalf("连接存量错位应自愈：%+v", r)
	}
	if r := byIP["198.51.100.9"]; !r.ViaRelay || r.City != "" || r.ISP != "" {
		t.Fatalf("中转来源应重判 via_relay 清城市：%+v", r)
	}
	if r := byIP["114.114.114.114"]; r.Source != "relay" || r.City != "南京" || !r.ViaRelay {
		t.Fatalf("relay 采集记录真实城市不应被清：%+v", r)
	}
}

// TestOnlineCardRemoved1509 总览 status 不再带
// online_users/total_users；列表接口带 relay_unattributed、
// devices 与 connections 两区互不影响。
func TestOnlineCardRemovedAndList1509(t *testing.T) {
	s := newConnTestServer(t)
	seedRelayNode1509(s)
	now := time.Now()
	rec := httptest.NewRecorder()
	s.handleStatus(rec, httptest.NewRequest("GET", "/api/v1/status", nil))
	var status map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatalf("解析 status 失败：%v", err)
	}
	for _, gone := range []string{"online_users", "total_users"} {
		if _, ok := status[gone]; ok {
			t.Fatalf("status 不应再带 %s", gone)
		}
	}
	for _, f := range []string{"handlers.go", "traffic_dashboard.go"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), `"online_users":`) {
			t.Fatalf("%s 不应再下发 online_users 字段", f)
		}
	}
	// 两区互不影响 + 未归属随列表回。
	s.devices.heartbeat("su-aaaaaaaaaaaa", &userDeviceRec{DeviceID: "dev-1509-02", Platform: "android_phone", LastIP: "202.96.128.86", City: "广州", ISP: "电信"}, now)
	seedViaRelay1509(s, "subuser:su-aaaaaaaaaaaa", now)
	seedViaRelay1509(s, "subuser:su-bbbbbbbbbbbb", now)
	s.ingestRelayConnections(relayRaw1509([]relayConnEntry{
		{ListenPort: 30004, RemoteAddr: "203.0.113.7", RemotePort: 17691, Proto: "tcp", SourceIP: "202.96.128.86", LastSeen: now.Unix()},
	}), now)
	rec2 := httptest.NewRecorder()
	s.handleSubUsersList(rec2, httptest.NewRequest("GET", "/api/v1/subscriptions/users", nil))
	if rec2.Code != 200 {
		t.Fatalf("列表接口应 200，实际 %d：%s", rec2.Code, rec2.Body.String())
	}
	var resp struct {
		Users []struct {
			ID          string          `json:"id"`
			Devices     []userDeviceRec `json:"devices"`
			Connections []userConnRec   `json:"connections"`
		} `json:"users"`
		OnlineDevices     int                     `json:"online_devices"`
		OnlineConnections int                     `json:"online_connections"`
		RelayUnattributed []relayUnattributedItem `json:"relay_unattributed"`
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解列表响应失败：%v", err)
	}
	if resp.OnlineDevices != 1 {
		t.Fatalf("在线设备应 1（不受连接统计影响），实际 %d", resp.OnlineDevices)
	}
	if len(resp.RelayUnattributed) != 1 || resp.RelayUnattributed[0].City != "广州" {
		t.Fatalf("列表应带未归属来源：%+v", resp.RelayUnattributed)
	}
	for _, u := range resp.Users {
		if u.ID == "su-aaaaaaaaaaaa" && len(u.Devices) != 1 {
			t.Fatalf("甲设备应 1 台：%+v", u.Devices)
		}
	}
}
