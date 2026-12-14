package main

// 面板 1.4.110：IP 定位双离线库互校（纯真 qqwry＋ip2region）。
//
//   - 测试 IP 集城市断言（以选定库 20261209/2026-11-24 实测
//     为准）：深圳移动出口段显示广东·移动（运营商出口），
//     不再误标北京；各市电信/联通 DNS 样本城市正确。
//   - 互校口径样本、坏库降级、外部 qqwry.dat 覆盖与坏外部
//     库回退、存量自愈。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestVersion1510(t *testing.T) {
	if Version != "1.4.111" {
		t.Fatalf("Version 应为 1.4.111，实际 %q", Version)
	}
	vb, err := os.ReadFile("VERSION")
	if err != nil {
		t.Fatalf("读 VERSION 失败：%v", err)
	}
	if strings.TrimSpace(string(vb)) != "1.4.111" {
		t.Fatalf("VERSION 文件应为 1.4.111，实际 %q", strings.TrimSpace(string(vb)))
	}
}

func TestChangelog1510(t *testing.T) {
	b, err := os.ReadFile("../CHANGELOG.md")
	if err != nil {
		t.Fatalf("读 CHANGELOG 失败：%v", err)
	}
	s := string(b)
	if !strings.Contains(s, "### v1.4.110") {
		t.Fatal("CHANGELOG.md 里应有 ### v1.4.110 一节")
	}
	if strings.Index(s, "### v1.4.110") > strings.Index(s, "### v1.4.109") {
		t.Fatal("CHANGELOG.md 里 v1.4.110 一节应在 v1.4.109 之上（置顶）")
	}
	sec := s[strings.Index(s, "### v1.4.110"):]
	if i := strings.Index(sec[10:], "\n### v"); i >= 0 {
		sec = sec[:10+i]
	}
	for _, want := range []string{"双离线库互校", "运营商出口", "qqwry", "NOTICE.md"} {
		if !strings.Contains(sec, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.110 一节应提到：%s", want)
		}
	}
	// 教程与 NOTICE 同步。
	tut, err := os.ReadFile("../TUTORIAL.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"面板版本现状以 **1.4.111** 为准", "双库互校", "qqwry.dat", "运营商出口"} {
		if !strings.Contains(string(tut), want) {
			t.Fatalf("TUTORIAL.md 应提到：%s", want)
		}
	}
	notice, err := os.ReadFile("../NOTICE.md")
	if err != nil {
		t.Fatalf("读 NOTICE.md 失败：%v", err)
	}
	for _, want := range []string{"ip2region", "Apache", "纯真", "qqwry.dat"} {
		if !strings.Contains(string(notice), want) {
			t.Fatalf("NOTICE.md 应提到：%s", want)
		}
	}
	idx, err := os.ReadFile("web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(idx), "双库互校") || !strings.Contains(string(idx), "qqwry.dat") {
		t.Fatal("教程页 index.html 应同步双库互校与 qqwry.dat 更新口径")
	}
}

// TestIPLocationDualDB1510 测试 IP 集实测断言（内置双库）。
func TestIPLocationDualDB1510(t *testing.T) {
	s := newDeviceTestServer(t)
	cases := []struct{ ip, city, isp string }{
		// 深圳移动出口段：ip2region 单库误标北京，纯真查到
		// 广东（省）→ 显示广东·移动（运营商出口）。
		{"223.160.230.164", "广东", "移动（运营商出口）"},
		{"223.160.228.103", "广东", "移动（运营商出口）"},
		// 深圳电信：双库一致深圳。
		{"218.17.163.182", "深圳", "电信"},
		// 各市运营商 DNS 样本（城市已知）。
		{"202.96.128.86", "广州", "电信"},
		{"202.96.134.133", "深圳", "电信"},
		{"202.96.209.133", "上海", "电信"},
		{"202.106.0.20", "北京", "联通"},
		{"61.139.2.69", "成都", "电信"},
		{"202.103.24.68", "武汉", "电信"},
		{"202.101.172.35", "杭州", "电信"},
		{"222.246.129.80", "长沙", "电信"},
		// 纯真只有省份、与 ip2region 省份一致 → 用其城市。
		{"202.102.224.68", "郑州", "联通"},
		{"114.114.114.114", "南京", "南京新锋信息"},
	}
	for _, c := range cases {
		city, isp := s.ipLocation(c.ip)
		if city != c.city || isp != c.isp {
			t.Errorf("ipLocation(%s) = %q/%q，应 %q/%q", c.ip, city, isp, c.city, c.isp)
		}
	}
	// 境外走 ip2region 原结果，不被纯真中文串带偏。
	if city, isp := s.ipLocation("8.8.8.8"); city != "Mountain View" || isp != "Google LLC" {
		t.Errorf("8.8.8.8 = %q/%q，应 Mountain View/Google LLC", city, isp)
	}
}

// TestMergeIPLocation1510 互校口径样本。
func TestMergeIPLocation1510(t *testing.T) {
	cases := []struct {
		xProv, xCity, xISP, qq, city, isp string
	}{
		{"北京市", "北京", "移动", "中国–广东", "广东", "移动（运营商出口）"},
		{"广东省", "深圳", "电信", "中国–广东–深圳", "深圳", "电信"},
		{"河南省", "郑州", "联通", "中国–河南", "郑州", "联通"},
		{"", "", "", "中国–广东–深圳", "深圳", ""},
		{"", "", "", "中国–广东", "广东", ""},
		{"California", "Mountain View", "Google LLC", "美国–加利福尼亚州–圣克拉拉–山景城", "Mountain View", "Google LLC"},
		{"广东省", "广州", "电信", "", "广州", "电信"},
		{"", "未知", "", "美国", "未知", ""},
		{"内蒙古自治区", "呼和浩特", "联通", "中国–内蒙古", "呼和浩特", "联通"},
	}
	for _, c := range cases {
		city, isp := mergeIPLocation(c.xProv, c.xCity, c.xISP, c.qq)
		if city != c.city || isp != c.isp {
			t.Errorf("merge(%q,%q,%q,%q) = %q/%q，应 %q/%q",
				c.xProv, c.xCity, c.xISP, c.qq, city, isp, c.city, c.isp)
		}
	}
}

// TestIPDBDegrade1510 坏外部库回退内置、双库全无降级未知、
// 外部 qqwry.dat 覆盖生效（用内置紧凑库反推不出原始格式，
// 这里构造最小原始 qqwry.dat 验证解析与覆盖）。
func TestIPDBDegrade1510(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "qqwry.dat"), []byte("坏库"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "ip2region_v4.xdb"), []byte("坏库"), 0o600); err != nil {
		t.Fatal(err)
	}
	db := loadIPLocationDB(home)
	if db == nil || db.qq == nil || db.xdb == nil {
		t.Fatalf("坏外部库应回退内置双库：%+v", db)
	}
	s := &Server{ipDB: db}
	if city, _ := s.ipLocation("223.160.230.164"); city != "广东" {
		t.Fatalf("回退内置库后应查广东，实际 %q", city)
	}
	// 双库全无 → 未知，不 panic。
	s2 := &Server{}
	if city, isp := s2.ipLocation("202.96.128.86"); city != "未知" || isp != "" {
		t.Fatalf("无库应未知，实际 %q/%q", city, isp)
	}
	// 坏紧凑库/坏原始库解析返回 nil。
	if parseCompactQQWry([]byte("garbage")) != nil {
		t.Fatal("坏紧凑库应返回 nil")
	}
	if parseRawQQWry([]byte("garbage!")) != nil {
		t.Fatal("坏原始库应返回 nil")
	}
	// 最小原始 qqwry.dat：一条记录覆盖全部 IPv4，
	// 位置「中国–广东–深圳」（GBK）。
	loc := []byte{0xD6, 0xD0, 0xB9, 0xFA, 0xA8, 0x43, 0xB9, 0xE3, 0xB6, 0xAB,
		0xA8, 0x43, 0xC9, 0xEE, 0xDB, 0xDA, 0} // 中国–广东–深圳\0（– 为 GBK A843）
	raw := make([]byte, 0, 64)
	raw = append(raw, 8, 0, 0, 0, 8, 0, 0, 0) // first=last=8
	raw = append(raw, 0, 0, 0, 0, 15, 0, 0)   // start=0, rec=15
	raw = append(raw, 0xff, 0xff, 0xff, 0xff) // end
	raw = append(raw, loc...)
	qq := parseRawQQWry(raw)
	if qq == nil {
		t.Fatal("最小原始 qqwry.dat 应解析成功")
	}
	if got := qq.lookup("223.160.230.164"); got != "中国–广东–深圳" {
		t.Fatalf("外部库 lookup = %q，应 中国–广东–深圳", got)
	}
	// 外部库覆盖：放进数据目录后 load 应优先用它。
	home2 := t.TempDir()
	if err := os.WriteFile(filepath.Join(home2, "qqwry.dat"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	db2 := loadIPLocationDB(home2)
	s3 := &Server{ipDB: db2}
	if city, isp := s3.ipLocation("202.106.0.20"); city != "深圳" || isp != "联通" {
		t.Fatalf("外部 qqwry 覆盖后应深圳/联通，实际 %q/%q", city, isp)
	}
}

// TestHealStoredLocations1510 存量误标北京的移动段记录
// 展示前重算为广东·移动（运营商出口）。
func TestHealStoredLocations1510(t *testing.T) {
	s := newDeviceTestServer(t)
	now := time.Now()
	s.devices.heartbeat("su-aaaaaaaaaaaa", &userDeviceRec{
		DeviceID: "dev-1510-01", Platform: "android_phone",
		LastIP: "223.160.230.164", City: "北京", ISP: "移动",
	}, now)
	s.conns.recordBatch([]connIngestEntry{
		{userKey: "subuser:su-aaaaaaaaaaaa", rec: &userConnRec{
			IP: "223.160.228.103", Protocol: "vless", NodeID: 7,
			City: "北京", ISP: "移动"}},
	}, now)
	s.healStoredLocations()
	devs := s.devices.devicesOf("su-aaaaaaaaaaaa", now)
	if len(devs) != 1 || devs[0].City != "广东" || devs[0].ISP != "移动（运营商出口）" {
		t.Fatalf("设备存量应自愈为 广东/移动（运营商出口）：%+v", devs)
	}
	conns := s.conns.connsOf("subuser:su-aaaaaaaaaaaa", now)
	if len(conns) != 1 || conns[0].City != "广东" || conns[0].ISP != "移动（运营商出口）" {
		t.Fatalf("连接存量应自愈为 广东/移动（运营商出口）：%+v", conns)
	}
}
