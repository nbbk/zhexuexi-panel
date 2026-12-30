package main

// ---------- v1.4.115：入站监控通知两级开关（全局＋入站） ----------

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestVersion1515(t *testing.T) {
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

func TestChangelog1515(t *testing.T) {
	b, err := os.ReadFile("../CHANGELOG.md")
	if err != nil {
		t.Fatalf("读 CHANGELOG 失败：%v", err)
	}
	s := string(b)
	if !strings.Contains(s, "### v1.4.115") {
		t.Fatal("CHANGELOG.md 里应有 ### v1.4.115 一节")
	}
	if strings.Index(s, "### v1.4.115") > strings.Index(s, "### v1.4.114") {
		t.Fatal("CHANGELOG.md 里 v1.4.115 一节应在 v1.4.114 之上（置顶）")
	}
	sec := s[strings.Index(s, "### v1.4.115"):]
	if i := strings.Index(sec[10:], "\n### v"); i >= 0 {
		sec = sec[:10+i]
	}
	for _, want := range []string{"入站监控通知", "全局开关", "通知关", "节点整体离线通知不受"} {
		if !strings.Contains(sec, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.115 一节应提到：%s", want)
		}
	}
}

func TestTutorial1515(t *testing.T) {
	tut, err := os.ReadFile("../TUTORIAL.md")
	if err != nil {
		t.Fatalf("读 TUTORIAL.md 失败：%v", err)
	}
	for _, want := range []string{"面板版本现状以 **1.4.118** 为准", "入站监控通知开关", "两级都开才发", "节点整体离线通知是节点级的"} {
		if !strings.Contains(string(tut), want) {
			t.Fatalf("TUTORIAL.md 应提到：%s", want)
		}
	}
	idx, err := os.ReadFile("web/index.html")
	if err != nil {
		t.Fatalf("读 index.html 失败：%v", err)
	}
	for _, want := range []string{`id="nodes-ib-monitor-notify"`, `id="inbound-monitor-notify"`, "入站 TLS 探活通知有两级开关"} {
		if !strings.Contains(string(idx), want) {
			t.Fatalf("index.html 应含：%s", want)
		}
	}
	app, err := os.ReadFile("web/app.js")
	if err != nil {
		t.Fatalf("读 app.js 失败：%v", err)
	}
	for _, want := range []string{"nodes-ib-edit-monitor-notify", "monitor_notify", "inbound_monitor_notify", `"h211"`, `"h212"`, "通知关"} {
		if !strings.Contains(string(app), want) {
			t.Fatalf("app.js 应含：%s", want)
		}
	}
}

// tlsAlertRound1515 跑一轮探活告警评估（单节点单入站）。
func tlsAlertRound1515(s *Server, ib NodeInbound, ok bool, now time.Time) {
	node := BackendNode{ID: 1, Name: "测试节点", Address: "127.0.0.1",
		LastTrafficAt: now.Unix(), HealthAt: now.Unix(), HealthXrayRunning: true,
		Inbounds: []NodeInbound{ib}}
	res := &tlsProbeNodeResult{NodeID: 1, NodeName: "测试节点", Inbounds: []tlsProbeInboundResult{
		{Tag: ib.InboundTag, Target: "127.0.0.1:443", OK: ok, Error: "connection refused"},
	}}
	s.evaluateTLSProbeAlerts([]BackendNode{node}, []*tlsProbeNodeResult{res}, now)
}

// TestMonitorNotifyQuadrants1515 全局×入站四象限：两级都开才发
// Telegram；任一级关只抑制 Telegram，审计（失败＋恢复）照常记，
// 状态机照常推进（持续提醒也在抑制范围内）。
func TestMonitorNotifyQuadrants1515(t *testing.T) {
	cases := []struct {
		name    string
		global  *bool
		inbound *bool
		wantTG  int
	}{
		{"全局缺省开+入站缺省开", nil, nil, 3},
		{"全局开+入站开", boolPtr(true), boolPtr(true), 3},
		{"全局开+入站关", boolPtr(true), boolPtr(false), 0},
		{"全局关+入站开", boolPtr(false), boolPtr(true), 0},
		{"全局关+入站关", boolPtr(false), boolPtr(false), 0},
		{"全局缺省开+入站关", nil, boolPtr(false), 0},
		{"全局关+入站缺省开", boolPtr(false), nil, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newTestServer1350(t)
			got := captureTelegram140(t)
			enableTelegram140(s)
			s.cfg.InboundMonitorNotify = c.global
			ib := NodeInbound{NodeID: 1, InboundTag: "reality-443", Protocol: "vless", Port: 443, Enabled: true, MonitorNotify: c.inbound}
			now := time.Now()
			tlsAlertRound1515(s, ib, false, now)                     // 首次失败
			tlsAlertRound1515(s, ib, false, now.Add(61*time.Minute)) // 持续提醒
			tlsAlertRound1515(s, ib, true, now.Add(62*time.Minute))  // 恢复
			if len(*got) != c.wantTG {
				t.Fatalf("Telegram 应发 %d 条，实际 %d 条：%v", c.wantTG, len(*got), *got)
			}
			ents := auditEntries1474(t, s, "TLS 探活")
			if len(ents) != 2 {
				t.Fatalf("审计应记 2 条（失败＋恢复），实际 %+v", ents)
			}
		})
	}
}

// TestMonitorNotifyReopen1515 关着时失败不发、审计照记；中途重新
// 打开后持续提醒与恢复按状态机正常发。
func TestMonitorNotifyReopen1515(t *testing.T) {
	s := newTestServer1350(t)
	got := captureTelegram140(t)
	enableTelegram140(s)
	ib := NodeInbound{NodeID: 1, InboundTag: "reality-443", Protocol: "vless", Port: 443, Enabled: true, MonitorNotify: boolPtr(false)}
	now := time.Now()
	tlsAlertRound1515(s, ib, false, now)
	if len(*got) != 0 {
		t.Fatalf("入站通知关时失败不应发 Telegram，实际 %v", *got)
	}
	ib.MonitorNotify = boolPtr(true)
	tlsAlertRound1515(s, ib, false, now.Add(61*time.Minute))
	tlsAlertRound1515(s, ib, true, now.Add(62*time.Minute))
	if len(*got) != 2 || !strings.Contains((*got)[0], "仍失败") || !strings.Contains((*got)[1], "恢复") {
		t.Fatalf("重新打开后应发持续提醒＋恢复，实际 %v", *got)
	}
	if ents := auditEntries1474(t, s, "TLS 探活"); len(ents) != 2 {
		t.Fatalf("审计应记 2 条，实际 %+v", ents)
	}
}

// TestMonitorNotifyCreateEdit1515 创建/编辑接口：新建没带默认开、
// 带 false 落盘关；编辑没带保留原值、带值按值改；视图回有效值。
func TestMonitorNotifyCreateEdit1515(t *testing.T) {
	s := newTestServer1400(t)
	h := s.routes()
	ck := loginTestCookie(t, h)
	id, _ := createNode1400(t, h, ck, "node-notify", "203.0.113.21")
	_, ibA := createInbound1401(t, h, ck, id,
		`{"inbound_tag":"reality-443","protocol":"vless","transport":"reality","security":"reality","port":443,"sni":"www.microsoft.com"}`)
	if ibA["monitor_notify"] != true {
		t.Fatalf("新建没带 monitor_notify 应默认开，实际 %v", ibA["monitor_notify"])
	}
	ibBID, ibB := createInbound1401(t, h, ck, id,
		`{"inbound_tag":"reality-8443","protocol":"vless","transport":"reality","security":"reality","port":8443,"sni":"www.microsoft.com","monitor_notify":false}`)
	if ibB["monitor_notify"] != false {
		t.Fatalf("新建带 monitor_notify=false 应关，实际 %v", ibB["monitor_notify"])
	}
	base := "/api/v1/nodes/" + itoa1400(id) + "/inbounds/" + itoa1400(ibBID)
	// 编辑没带字段：保留关。
	code, body := authed1400(t, h, ck, "PUT", base, `{"enabled":true}`)
	if code != 200 {
		t.Fatalf("编辑应 200，实际 %d：%s", code, body)
	}
	if edited := respMap1400(t, body)["inbound"].(map[string]any); edited["monitor_notify"] != false {
		t.Fatalf("编辑没带 monitor_notify 应保留关，实际 %v", edited["monitor_notify"])
	}
	// 编辑带 true：打开。
	code, body = authed1400(t, h, ck, "PUT", base, `{"monitor_notify":true}`)
	if code != 200 {
		t.Fatalf("编辑应 200，实际 %d：%s", code, body)
	}
	if edited := respMap1400(t, body)["inbound"].(map[string]any); edited["monitor_notify"] != true {
		t.Fatalf("编辑带 monitor_notify=true 应开，实际 %v", edited["monitor_notify"])
	}
	// 老数据 nil：视图回 true；显式 false 回 false。
	if v := sanitizedInbound(NodeInbound{}); v.MonitorNotify == nil || !*v.MonitorNotify {
		t.Fatal("老数据 nil 视图应回 monitor_notify=true")
	}
	if v := sanitizedInbound(NodeInbound{MonitorNotify: boolPtr(false)}); v.MonitorNotify == nil || *v.MonitorNotify {
		t.Fatal("显式 false 视图应回 monitor_notify=false")
	}
}

// TestMonitorNotifyGlobalSetting1515 设置接口：全局开关落盘、
// 缺字段保留原值、设置视图回有效值（缺省开）。
func TestMonitorNotifyGlobalSetting1515(t *testing.T) {
	s := newTestServer1400(t)
	h := s.routes()
	ck := loginTestCookie(t, h)
	if !s.inboundMonitorNotifyEnabled() {
		t.Fatal("老配置缺字段时全局开关应默认开")
	}
	code, body := authed1400(t, h, ck, "POST", "/api/v1/settings/telegram",
		`{"enabled":false,"chat_id":"","inbound_monitor_notify":false}`)
	if code != 200 {
		t.Fatalf("保存设置应 200，实际 %d：%s", code, body)
	}
	if s.inboundMonitorNotifyEnabled() {
		t.Fatal("全局开关关后有效值应为关")
	}
	// 缺字段再保存：保留关。
	code, body = authed1400(t, h, ck, "POST", "/api/v1/settings/telegram",
		`{"enabled":false,"chat_id":""}`)
	if code != 200 {
		t.Fatalf("保存设置应 200，实际 %d：%s", code, body)
	}
	if s.inboundMonitorNotifyEnabled() {
		t.Fatal("缺字段保存应保留全局关")
	}
	// 设置视图回有效值。
	code, body = authed1400(t, h, ck, "GET", "/api/v1/settings", "")
	if code != 200 || !strings.Contains(body, `"inbound_monitor_notify":false`) {
		t.Fatalf("设置视图应回 inbound_monitor_notify=false，实际 %d：%s", code, body)
	}
	// 重新打开。
	code, _ = authed1400(t, h, ck, "POST", "/api/v1/settings/telegram",
		`{"enabled":false,"chat_id":"","inbound_monitor_notify":true}`)
	if code != 200 || !s.inboundMonitorNotifyEnabled() {
		t.Fatal("全局开关重新打开后有效值应为开")
	}
}

// TestMonitorNotifyTwin1515 孪生自动创建继承原入站开关；之后同步
// 连接字段不覆盖孪生自己的开关。
func TestMonitorNotifyTwin1515(t *testing.T) {
	orig := hopInbound1476("reality-443", "vless", 443)
	orig.MonitorNotify = boolPtr(false)
	node := &BackendNode{ID: 1, Name: "n", Inbounds: []NodeInbound{orig}}
	tw, err := buildUpstreamTwin(node, &orig, "127.0.0.1", 1080, "", "", "custom", "", func() int64 { return 99 })
	if err != nil {
		t.Fatalf("建孪生失败：%v", err)
	}
	if tw.MonitorNotify == nil || *tw.MonitorNotify {
		t.Fatalf("孪生应继承原入站的关，实际 %v", tw.MonitorNotify)
	}
	// 孪生自己打开后，同步连接字段不被原入站覆盖。
	tw.MonitorNotify = boolPtr(true)
	copyUpstreamTwinFields(&tw, &orig)
	if tw.MonitorNotify == nil || !*tw.MonitorNotify {
		t.Fatal("同步连接字段不应覆盖孪生自己的监控通知开关")
	}
	// 默认三件套三条都默认开（源码口径）。
	src, err := os.ReadFile("node_inbounds.go")
	if err != nil {
		t.Fatalf("读 node_inbounds.go 失败：%v", err)
	}
	if n := strings.Count(string(src), "MonitorNotify: boolPtr(true)"); n != 3 {
		t.Fatalf("默认三件套应三条都写 MonitorNotify 默认开，实际 %d 处", n)
	}
}
