package main

// 面板 1.4.107：心跳平台取值细分设备形态。
//
//   - 新取值 android_phone/android_tablet/android_tv/ios_phone/
//     ios_tablet 原样存储；旧值 android/ios 继续接受；未知归 other。
//   - 在线统计页显示名在前端 DEVICE_PLATFORM_NAMES（jsdom 覆盖）。

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestVersion1507(t *testing.T) {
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

func TestChangelog1507(t *testing.T) {
	b, err := os.ReadFile("../CHANGELOG.md")
	if err != nil {
		t.Fatalf("读 CHANGELOG 失败：%v", err)
	}
	s := string(b)
	if !strings.Contains(s, "### v1.4.107") {
		t.Fatal("CHANGELOG.md 里应有 ### v1.4.107 一节")
	}
	if strings.Index(s, "### v1.4.107") > strings.Index(s, "### v1.4.106") {
		t.Fatal("CHANGELOG.md 里 v1.4.107 一节应在 v1.4.106 之上（置顶）")
	}
	sec := s[strings.Index(s, "### v1.4.107"):]
	if i := strings.Index(sec[10:], "\n### v"); i >= 0 {
		sec = sec[:10+i]
	}
	for _, want := range []string{"设备平台", "平板", "电视"} {
		if !strings.Contains(sec, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.107 一节应提到：%s", want)
		}
	}
	// 教程同步：版本现状句与平台细分说明。
	tb, err := os.ReadFile("../TUTORIAL.md")
	if err != nil {
		t.Fatalf("读 TUTORIAL 失败：%v", err)
	}
	if !strings.Contains(string(tb), "面板版本现状以 **1.4.113** 为准") {
		t.Fatal("TUTORIAL.md 版本现状句应是 1.4.113")
	}
	if !strings.Contains(string(tb), "安卓平板") || !strings.Contains(string(tb), "安卓电视") {
		t.Fatal("TUTORIAL.md 设备节应提到安卓平板/安卓电视")
	}
}

func TestHeartbeatPlatforms1507(t *testing.T) {
	s := newDeviceTestServer(t)
	tokA, _ := s.clientSessions.create("usera", "su-aaaaaaaaaaaa")
	// 新形态取值＋旧值＋未知值，各一台设备上报。
	platforms := []string{
		"android_phone", "android_tablet", "android_tv",
		"ios_phone", "ios_tablet",
		"android", "ios", "windows", "macos", "linux",
		"smart_fridge",
	}
	for i, p := range platforms {
		body := `{"device_id":"dev-1507-` + string(rune('a'+i)) + `","platform":"` + p + `","app_version":"0.1.81"}`
		if rec := heartbeatReq(t, s, tokA, body, "114.114.114.114:1234"); rec.Code != 200 {
			t.Fatalf("平台 %s 心跳应 200，实际 %d %s", p, rec.Code, rec.Body.String())
		}
	}
	devs := s.devices.devicesOf("su-aaaaaaaaaaaa", time.Now())
	if len(devs) != len(platforms) {
		t.Fatalf("应有 %d 台设备，实际 %d", len(platforms), len(devs))
	}
	got := map[string]bool{}
	for _, d := range devs {
		got[d.Platform] = true
	}
	for _, want := range []string{
		"android_phone", "android_tablet", "android_tv",
		"ios_phone", "ios_tablet",
		"android", "ios", "windows", "macos", "linux", "other",
	} {
		if !got[want] {
			t.Fatalf("存储应含平台 %q，实际 %+v", want, devs)
		}
	}
	if got["smart_fridge"] {
		t.Fatal("未知平台不应原样存储，应归 other")
	}
	// 大小写与空白仍归一（沿用 1.4.106 口径）。
	if rec := heartbeatReq(t, s, tokA, `{"device_id":"dev-1507-z","platform":" Android_Tablet "}`, "114.114.114.114:1234"); rec.Code != 200 {
		t.Fatalf("大小写平台心跳应 200，实际 %d", rec.Code)
	}
	found := false
	for _, d := range s.devices.devicesOf("su-aaaaaaaaaaaa", time.Now()) {
		if d.DeviceID == "dev-1507-z" && d.Platform == "android_tablet" {
			found = true
		}
	}
	if !found {
		t.Fatal("Android_Tablet 应归一为 android_tablet 存储")
	}
}
