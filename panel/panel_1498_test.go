// ---------- v1.4.98：感叹号“!”说明弹窗不再顶掉底下弹窗 ----------

package main

import (
	"os"
	"strings"
	"testing"
)

// TestVersion1498 版本号与 VERSION 文件都是 1.4.113。
func TestVersion1498(t *testing.T) {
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

// TestChangelog1498 CHANGELOG 有 v1.4.113 一节（置顶，在 v1.4.113 之上），
// 写明 1.4.113 的内容（realm、镜像、SHA256）；v1.4.112 一节仍在下面，仍提审计规则、audit_rules、0.1.21（历史不动）；v1.4.111 一节仍在下面，仍提 favicon、浏览器标签图标、128px（历史不动）；v1.4.110 一节仍在下面，仍提双离线库互校、运营商出口、qqwry（历史不动）；v1.4.109 一节仍在下面，仍提中转入口、未归属、经中转（历史不动）；v1.4.108 一节仍在下面，仍提第三方连接、连接来源、经中转（历史不动）；v1.4.106 一节仍在下面，仍提设备、心跳、IP 定位（历史不动）；v1.4.104 一节仍在下面，仍提在线、离线、最近活跃（历史不动）；v1.4.107 一节仍在下面，仍提设备平台、平板、电视（历史不动）；v1.4.105 一节仍在下面，仍提在线统计、独立页面、今日活跃（历史不动）；v1.4.103 一节仍在下面，仍提弹窗选、新建、radio（历史不动）；v1.4.102 一节仍在下面，仍提七套主题、布局、液态玻璃（历史不动）；v1.4.101 一节仍在下面，仍提 液态玻璃、置顶栏、弹簧（历史不动）；v1.4.98 一节仍在下面，仍提
// 感叹号、说明弹窗、入站编辑（历史不动）；v1.4.97 一节仍在下面，仍提
// 普通、Flow、回填（历史不动）。
func TestChangelog1498(t *testing.T) {
	b, err := os.ReadFile("../CHANGELOG.md")
	if err != nil {
		t.Fatalf("读 CHANGELOG 失败：%v", err)
	}
	s := string(b)
	if !strings.Contains(s, "### v1.4.113") {
		t.Fatal("CHANGELOG.md 里应有 ### v1.4.113 一节")
	}
	if strings.Index(s, "### v1.4.113") > strings.Index(s, "### v1.4.112") {
		t.Fatal("CHANGELOG.md 里 v1.4.113 一节应在 v1.4.113 之上（置顶）")
	}
	sec := s[strings.Index(s, "### v1.4.113"):]
	if i := strings.Index(sec[10:], "\n### v"); i >= 0 {
		sec = sec[:10+i]
	}
	for _, want := range []string{"realm", "镜像", "SHA256"} {
		if !strings.Contains(sec, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.113 一节应提到：%s", want)
		}
	}
	// v1.4.112 一节仍在下面，历史内容不动：仍提审计规则、audit_rules、0.1.21。
	sec112 := s[strings.Index(s, "### v1.4.112"):]
	if i := strings.Index(sec112[10:], "\n### v"); i >= 0 {
		sec112 = sec112[:10+i]
	}
	for _, want := range []string{"审计规则", "audit_rules", "0.1.21"} {
		if !strings.Contains(sec112, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.112 一节应仍提到：%s", want)
		}
	}
	if strings.Index(s, "### v1.4.112") > strings.Index(s, "### v1.4.111") {
		t.Fatal("CHANGELOG.md 里 v1.4.112 一节应在 v1.4.111 之上（历史）")
	}
	// v1.4.111 一节仍在下面，历史内容不动：仍提 favicon、浏览器标签图标、128px。
	sec111 := s[strings.Index(s, "### v1.4.111"):]
	if i := strings.Index(sec111[10:], "\n### v"); i >= 0 {
		sec111 = sec111[:10+i]
	}
	for _, want := range []string{"favicon", "浏览器标签图标", "128px"} {
		if !strings.Contains(sec111, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.111 一节应仍提到：%s", want)
		}
	}
	if strings.Index(s, "### v1.4.111") > strings.Index(s, "### v1.4.110") {
		t.Fatal("CHANGELOG.md 里 v1.4.111 一节应在 v1.4.110 之上（历史）")
	}
	// v1.4.110 一节仍在下面，历史内容不动：仍提 双离线库互校、运营商出口、qqwry。
	sec110 := s[strings.Index(s, "### v1.4.110"):]
	if i := strings.Index(sec110[10:], "\n### v"); i >= 0 {
		sec110 = sec110[:10+i]
	}
	for _, want := range []string{"双离线库互校", "运营商出口", "qqwry"} {
		if !strings.Contains(sec110, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.110 一节应仍提到：%s", want)
		}
	}
	if strings.Index(s, "### v1.4.110") > strings.Index(s, "### v1.4.109") {
		t.Fatal("CHANGELOG.md 里 v1.4.110 一节应在 v1.4.109 之上（历史）")
	}
	// v1.4.109 一节仍在下面，历史内容不动：仍提 中转入口、未归属、经中转。
	sec109 := s[strings.Index(s, "### v1.4.109"):]
	if i := strings.Index(sec109[10:], "\n### v"); i >= 0 {
		sec109 = sec109[:10+i]
	}
	for _, want := range []string{"中转入口", "未归属", "经中转"} {
		if !strings.Contains(sec109, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.109 一节应仍提到：%s", want)
		}
	}
	if strings.Index(s, "### v1.4.109") > strings.Index(s, "### v1.4.108") {
		t.Fatal("CHANGELOG.md 里 v1.4.109 一节应在 v1.4.108 之上（历史）")
	}
	// v1.4.108 一节仍在下面，历史内容不动：仍提 第三方连接、连接来源、经中转。
	sec108 := s[strings.Index(s, "### v1.4.108"):]
	if i := strings.Index(sec108[10:], "\n### v"); i >= 0 {
		sec108 = sec108[:10+i]
	}
	for _, want := range []string{"第三方连接", "连接来源", "经中转"} {
		if !strings.Contains(sec108, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.108 一节应仍提到：%s", want)
		}
	}
	if strings.Index(s, "### v1.4.108") > strings.Index(s, "### v1.4.107") {
		t.Fatal("CHANGELOG.md 里 v1.4.108 一节应在 v1.4.107 之上（历史）")
	}
	// v1.4.107 一节仍在下面，历史内容不动：仍提 设备平台、平板、电视。
	sec107 := s[strings.Index(s, "### v1.4.107"):]
	if i := strings.Index(sec107[10:], "\n### v"); i >= 0 {
		sec107 = sec107[:10+i]
	}
	for _, want := range []string{"设备平台", "平板", "电视"} {
		if !strings.Contains(sec107, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.107 一节应仍提到：%s", want)
		}
	}
	if strings.Index(s, "### v1.4.107") > strings.Index(s, "### v1.4.106") {
		t.Fatal("CHANGELOG.md 里 v1.4.107 一节应在 v1.4.106 之上（历史）")
	}
	// v1.4.106 一节仍在下面，历史内容不动：仍提 设备、心跳、IP 定位。
	sec106 := s[strings.Index(s, "### v1.4.106"):]
	if i := strings.Index(sec106[10:], "\n### v"); i >= 0 {
		sec106 = sec106[:10+i]
	}
	for _, want := range []string{"设备", "心跳", "IP 定位"} {
		if !strings.Contains(sec106, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.106 一节应仍提到：%s", want)
		}
	}
	if strings.Index(s, "### v1.4.106") > strings.Index(s, "### v1.4.105") {
		t.Fatal("CHANGELOG.md 里 v1.4.106 一节应在 v1.4.105 之上（历史）")
	}
	// v1.4.105 一节仍在下面，历史内容不动：仍提 在线统计、独立页面、今日活跃。
	sec105 := s[strings.Index(s, "### v1.4.105"):]
	if i := strings.Index(sec105[10:], "\n### v"); i >= 0 {
		sec105 = sec105[:10+i]
	}
	for _, want := range []string{"在线统计", "独立页面", "今日活跃"} {
		if !strings.Contains(sec105, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.105 一节应仍提到：%s", want)
		}
	}
	if strings.Index(s, "### v1.4.105") > strings.Index(s, "### v1.4.104") {
		t.Fatal("CHANGELOG.md 里 v1.4.105 一节应在 v1.4.104 之上（历史）")
	}
	// v1.4.104 一节仍在下面，历史内容不动：仍提 在线、离线、最近活跃。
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
	// v1.4.103 一节仍在下面，历史内容不动：仍提 弹窗选、新建、radio。
	sec103 := s[strings.Index(s, "### v1.4.103"):]
	if i := strings.Index(sec103[10:], "\n### v"); i >= 0 {
		sec103 = sec103[:10+i]
	}
	for _, want := range []string{"弹窗选", "新建", "radio"} {
		if !strings.Contains(sec103, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.103 一节应仍提到：%s", want)
		}
	}
	if strings.Index(s, "### v1.4.103") > strings.Index(s, "### v1.4.102") {
		t.Fatal("CHANGELOG.md 里 v1.4.103 一节应在 v1.4.102 之上（历史）")
	}
	// v1.4.102 一节仍在下面，历史内容不动：仍提 七套主题、布局、液态玻璃。
	sec102 := s[strings.Index(s, "### v1.4.102"):]
	if i := strings.Index(sec102[10:], "\n### v"); i >= 0 {
		sec102 = sec102[:10+i]
	}
	for _, want := range []string{"七套主题", "布局", "液态玻璃"} {
		if !strings.Contains(sec102, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.102 一节应仍提到：%s", want)
		}
	}
	if strings.Index(s, "### v1.4.102") > strings.Index(s, "### v1.4.101") {
		t.Fatal("CHANGELOG.md 里 v1.4.102 一节应在 v1.4.101 之上（历史）")
	}
	// v1.4.101 一节仍在下面，历史内容不动：仍提 液态玻璃、置顶栏、弹簧。
	sec101 := s[strings.Index(s, "### v1.4.101"):]
	if i := strings.Index(sec101[10:], "\n### v"); i >= 0 {
		sec101 = sec101[:10+i]
	}
	for _, want := range []string{"液态玻璃", "置顶栏", "弹簧"} {
		if !strings.Contains(sec101, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.101 一节应仍提到：%s", want)
		}
	}
	if strings.Index(s, "### v1.4.101") > strings.Index(s, "### v1.4.100") {
		t.Fatal("CHANGELOG.md 里 v1.4.101 一节应在 v1.4.100 之上（历史）")
	}
	// v1.4.100 一节仍在下面，历史内容不动：仍提 C 链接、上游孪生、upstream_twin_of。
	sec100 := s[strings.Index(s, "### v1.4.100"):]
	if i := strings.Index(sec100[10:], "\n### v"); i >= 0 {
		sec100 = sec100[:10+i]
	}
	for _, want := range []string{"C 链接", "上游孪生", "upstream_twin_of"} {
		if !strings.Contains(sec100, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.100 一节应仍提到：%s", want)
		}
	}
	if strings.Index(s, "### v1.4.100") > strings.Index(s, "### v1.4.99") {
		t.Fatal("CHANGELOG.md 里 v1.4.100 一节应在 v1.4.99 之上（历史）")
	}
	// v1.4.99 一节仍在下面，历史内容不动：仍提 出口 IP 版本、上游能力探测、egress_ip_version。
	sec99 := s[strings.Index(s, "### v1.4.99"):]
	if i := strings.Index(sec99[10:], "\n### v"); i >= 0 {
		sec99 = sec99[:10+i]
	}
	for _, want := range []string{"出口 IP 版本", "上游能力探测", "egress_ip_version"} {
		if !strings.Contains(sec99, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.99 一节应仍提到：%s", want)
		}
	}
	if strings.Index(s, "### v1.4.99") > strings.Index(s, "### v1.4.98") {
		t.Fatal("CHANGELOG.md 里 v1.4.99 一节应在 v1.4.98 之上（历史）")
	}
	// v1.4.98 一节仍在下面，历史内容不动：仍提 感叹号、说明弹窗、入站编辑。
	sec98 := s[strings.Index(s, "### v1.4.98"):]
	if i := strings.Index(sec98[10:], "\n### v"); i >= 0 {
		sec98 = sec98[:10+i]
	}
	for _, want := range []string{"感叹号", "说明弹窗", "入站编辑"} {
		if !strings.Contains(sec98, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.98 一节应仍提到：%s", want)
		}
	}
	if strings.Index(s, "### v1.4.98") > strings.Index(s, "### v1.4.97") {
		t.Fatal("CHANGELOG.md 里 v1.4.98 一节应在 v1.4.97 之上（历史）")
	}

	sec97 := s[strings.Index(s, "### v1.4.97"):]
	if i := strings.Index(sec97[10:], "\n### v"); i >= 0 {
		sec97 = sec97[:10+i]
	}
	for _, want := range []string{"普通", "Flow", "回填"} {
		if !strings.Contains(sec97, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.97 一节应仍提到：%s", want)
		}
	}
}

// TestTutorialVersion1498 仓库教程的版本现状句是 1.4.113，并提到感叹号
// 说明弹窗（关说明只关说明，入站编辑弹窗不被顶掉）。
func TestTutorialVersion1498(t *testing.T) {
	tut, err := os.ReadFile("../TUTORIAL.md")
	if err != nil {
		t.Fatalf("读 TUTORIAL.md 失败：%v", err)
	}
	if !strings.Contains(string(tut), "面板版本现状以 **1.4.113** 为准") {
		t.Fatal("TUTORIAL.md 版本现状句应是 1.4.113")
	}
	if !strings.Contains(string(tut), "感叹号") {
		t.Fatal("TUTORIAL.md 应提到感叹号说明弹窗")
	}
}
