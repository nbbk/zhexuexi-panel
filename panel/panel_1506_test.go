package main

// 面板 1.4.106：客户端心跳＋设备清单＋IP 城市定位。
//
//   - 心跳接口会话令牌鉴权，只能报自己；无凭证 401。
//   - 设备增删、30 天过期、30 秒节流、每用户上限。
//   - IP 离线库定位（已知 IP 有城市、内网未知口径）；库损坏
//     降级，面板仍能启动、在线统计接口仍可用。

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestVersion1506(t *testing.T) {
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

func TestChangelog1506(t *testing.T) {
	b, err := os.ReadFile("../CHANGELOG.md")
	if err != nil {
		t.Fatalf("读 CHANGELOG 失败：%v", err)
	}
	s := string(b)
	if !strings.Contains(s, "### v1.4.106") {
		t.Fatal("CHANGELOG.md 里应有 ### v1.4.106 一节")
	}
	if strings.Index(s, "### v1.4.106") > strings.Index(s, "### v1.4.105") {
		t.Fatal("CHANGELOG.md 里 v1.4.106 一节应在 v1.4.105 之上（置顶）")
	}
	sec := s[strings.Index(s, "### v1.4.106"):]
	if i := strings.Index(sec[10:], "\n### v"); i >= 0 {
		sec = sec[:10+i]
	}
	for _, want := range []string{"设备", "心跳", "IP 定位"} {
		if !strings.Contains(sec, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.106 一节应提到：%s", want)
		}
	}
}

func newDeviceTestServer(t *testing.T) *Server {
	t.Helper()
	t.Setenv("PANEL_INITIAL_PASSWORD", "test-password-1506")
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

func heartbeatReq(t *testing.T, s *Server, token, body, remoteAddr string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("POST", "/api/v1/client/heartbeat", strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if remoteAddr != "" {
		req.RemoteAddr = remoteAddr
	}
	rec := httptest.NewRecorder()
	s.requireClientAuth(s.handleClientHeartbeat)(rec, req)
	return rec
}

func TestHeartbeatAuth1506(t *testing.T) {
	s := newDeviceTestServer(t)
	body := `{"device_id":"dev-12345678","platform":"android","app_version":"0.1.80"}`
	// 无凭证拒绝。
	if rec := heartbeatReq(t, s, "", body, "114.114.114.114:1234"); rec.Code != 401 {
		t.Fatalf("无凭证应 401，实际 %d", rec.Code)
	}
	// 假凭证拒绝。
	if rec := heartbeatReq(t, s, "sess_deadbeef", body, "114.114.114.114:1234"); rec.Code != 401 {
		t.Fatalf("假凭证应 401，实际 %d", rec.Code)
	}
	// 甲的令牌只能记到甲名下，乙名下无设备（请求体没有用户
	// 字段可冒充）。
	tokA, _ := s.clientSessions.create("usera", "su-aaaaaaaaaaaa")
	if rec := heartbeatReq(t, s, tokA, body, "114.114.114.114:1234"); rec.Code != 200 {
		t.Fatalf("正常心跳应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	if got := s.devices.devicesOf("su-aaaaaaaaaaaa", time.Now()); len(got) != 1 {
		t.Fatalf("甲应有 1 台设备，实际 %d", len(got))
	}
	if got := s.devices.devicesOf("su-bbbbbbbbbbbb", time.Now()); len(got) != 0 {
		t.Fatalf("乙不应有设备，实际 %d", len(got))
	}
	// device_id 不合法拒绝。
	if rec := heartbeatReq(t, s, tokA, `{"device_id":"x!","platform":"android"}`, "114.114.114.114:1234"); rec.Code != 400 {
		t.Fatalf("非法 device_id 应 400，实际 %d", rec.Code)
	}
	// 未知平台归 other，不报错。
	if rec := heartbeatReq(t, s, tokA, `{"device_id":"dev-87654321","platform":"<script>"}`, "114.114.114.114:1234"); rec.Code != 200 {
		t.Fatalf("未知平台应 200，实际 %d", rec.Code)
	}
	devs := s.devices.devicesOf("su-aaaaaaaaaaaa", time.Now())
	foundOther := false
	for _, d := range devs {
		if d.Platform == "other" {
			foundOther = true
		}
	}
	if !foundOther {
		t.Fatalf("未知平台应归 other，实际 %+v", devs)
	}
}

func TestDeviceStore1506(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "user_devices.json")
	st := newUserDeviceStore(path)
	now := time.Now()
	st.heartbeat("su-1", &userDeviceRec{DeviceID: "dev-00000001", Platform: "android", LastIP: "1.2.3.4"}, now)
	// 节流窗口内同元数据重复心跳不写盘（文件 mtime 不变）。
	fi1, _ := os.Stat(path)
	st.heartbeat("su-1", &userDeviceRec{DeviceID: "dev-00000001", Platform: "android", LastIP: "1.2.3.4"}, now.Add(10*time.Second))
	fi2, _ := os.Stat(path)
	if !fi1.ModTime().Equal(fi2.ModTime()) {
		t.Fatal("节流窗口内重复心跳不应写盘")
	}
	// 元数据变化（换 IP）落盘更新。
	st.heartbeat("su-1", &userDeviceRec{DeviceID: "dev-00000001", Platform: "android", LastIP: "5.6.7.8", City: "广州"}, now.Add(15*time.Second))
	devs := st.devicesOf("su-1", now)
	if len(devs) != 1 || devs[0].LastIP != "5.6.7.8" || devs[0].City != "广州" {
		t.Fatalf("换 IP 后记录不对：%+v", devs)
	}
	// 持久化：重开 store 还在。
	st2 := newUserDeviceStore(path)
	if got := st2.devicesOf("su-1", now); len(got) != 1 {
		t.Fatalf("重启后设备应保留，实际 %d", len(got))
	}
	// 过期清理：31 天未见删掉。
	if got := st2.devicesOf("su-1", now.Add(31*24*time.Hour)); len(got) != 0 {
		t.Fatalf("过期设备应清理，实际 %d", len(got))
	}
	// 上限：超 20 台删最久未见。
	for i := 0; i < 25; i++ {
		st.heartbeat("su-2", &userDeviceRec{DeviceID: "dev-cap-" + strings.Repeat("x", 4) + string(rune('a'+i)), Platform: "windows"}, now.Add(time.Duration(i)*time.Minute))
	}
	if got := st.devicesOf("su-2", now.Add(time.Hour)); len(got) > deviceMaxPerUser {
		t.Fatalf("设备数应钳到 %d，实际 %d", deviceMaxPerUser, len(got))
	}
	// 文件损坏降级为空表，不 panic。
	if err := os.WriteFile(path, []byte("{坏了"), 0o600); err != nil {
		t.Fatal(err)
	}
	st3 := newUserDeviceStore(path)
	if got := st3.devicesOf("su-1", now); len(got) != 0 {
		t.Fatalf("损坏文件应降级为空，实际 %d", len(got))
	}
}

func TestIPLocation1506(t *testing.T) {
	s := newDeviceTestServer(t)
	// 已知公网 IP 应定位到城市（114 DNS 在江苏南京一带）。
	city, _ := s.ipLocation("114.114.114.114")
	if city == "" || city == "未知" || city == "内网" {
		t.Fatalf("114.114.114.114 应定位到城市，实际 %q", city)
	}
	// 内网/回环显示内网。
	for _, ip := range []string{"192.168.1.1", "10.0.0.5", "127.0.0.1"} {
		if c, _ := s.ipLocation(ip); c != "内网" {
			t.Fatalf("%s 应显示内网，实际 %q", ip, c)
		}
	}
	// 垃圾输入未知，不 panic。
	if c, _ := s.ipLocation("不是IP"); c != "未知" {
		t.Fatalf("垃圾 IP 应未知，实际 %q", c)
	}
}

func TestIPDBBrokenDegrade1506(t *testing.T) {
	// 数据目录放损坏的外部库：回退内置库或降级，面板照常
	// 启动、在线统计接口照常可用。
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "ip2region_v4.xdb"), []byte("坏库"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PANEL_INITIAL_PASSWORD", "test-password-1506")
	s, err := newServer(Env{PanelHome: home, RealmDir: t.TempDir(), KitDir: t.TempDir(), Port: 11111})
	if err != nil {
		t.Fatalf("坏 IP 库不应影响面板启动：%v", err)
	}
	s.cfg.SubUsers = []SubUser{{ID: "su-aaaaaaaaaaaa", Name: "甲", Username: "usera"}}
	req := httptest.NewRequest("GET", "/api/v1/subscriptions/users", nil)
	rec := httptest.NewRecorder()
	s.handleSubUsersList(rec, req)
	if rec.Code != 200 {
		t.Fatalf("在线统计接口应可用，实际 %d", rec.Code)
	}
	// 库整体不可用（nil）时定位降级未知，心跳仍可记录。
	s.ipDB = nil
	if c, _ := s.ipLocation("114.114.114.114"); c != "未知" {
		t.Fatalf("无库应未知，实际 %q", c)
	}
	tok, _ := s.clientSessions.create("usera", "su-aaaaaaaaaaaa")
	if rec := heartbeatReq(t, s, tok, `{"device_id":"dev-12345678","platform":"windows"}`, "114.114.114.114:1234"); rec.Code != 200 {
		t.Fatalf("无库心跳应 200，实际 %d", rec.Code)
	}
}

func TestUsersListDevices1506(t *testing.T) {
	s := newDeviceTestServer(t)
	tok, _ := s.clientSessions.create("usera", "su-aaaaaaaaaaaa")
	heartbeatReq(t, s, tok, `{"device_id":"dev-12345678","platform":"android","app_version":"0.1.80"}`, "114.114.114.114:1234")
	req := httptest.NewRequest("GET", "/api/v1/subscriptions/users", nil)
	rec := httptest.NewRecorder()
	s.handleSubUsersList(rec, req)
	var resp struct {
		OnlineDevices int `json:"online_devices"`
		Users         []struct {
			ID      string          `json:"id"`
			Devices []userDeviceRec `json:"devices"`
		} `json:"users"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析列表响应失败：%v", err)
	}
	if resp.OnlineDevices != 1 {
		t.Fatalf("在线设备应为 1，实际 %d", resp.OnlineDevices)
	}
	for _, u := range resp.Users {
		if u.ID == "su-aaaaaaaaaaaa" && len(u.Devices) != 1 {
			t.Fatalf("甲设备应为 1，实际 %d", len(u.Devices))
		}
		if u.ID == "su-bbbbbbbbbbbb" && len(u.Devices) != 0 {
			t.Fatalf("乙设备应为 0，实际 %d", len(u.Devices))
		}
	}
}
