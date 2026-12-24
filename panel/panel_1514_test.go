package main

// 面板 1.4.114：订阅转换重复判定修正（连接参数全相同才算重复，
// 同服务器同凭据但 WS path 等参数不同的节点不再误标重复）。

import (
	"os"
	"strings"
	"testing"
)

func TestVersion1514(t *testing.T) {
	if Version != "1.4.115" {
		t.Fatalf("Version 应为 1.4.115，实际 %q", Version)
	}
	vb, err := os.ReadFile("VERSION")
	if err != nil {
		t.Fatalf("读 VERSION 失败：%v", err)
	}
	if strings.TrimSpace(string(vb)) != "1.4.115" {
		t.Fatalf("VERSION 文件应为 1.4.115，实际 %q", strings.TrimSpace(string(vb)))
	}
}

func TestChangelog1514(t *testing.T) {
	b, err := os.ReadFile("../CHANGELOG.md")
	if err != nil {
		t.Fatalf("读 CHANGELOG 失败：%v", err)
	}
	s := string(b)
	if !strings.Contains(s, "### v1.4.114") {
		t.Fatal("CHANGELOG.md 里应有 ### v1.4.114 一节")
	}
	if strings.Index(s, "### v1.4.114") > strings.Index(s, "### v1.4.113") {
		t.Fatal("CHANGELOG.md 里 v1.4.114 一节应在 v1.4.113 之上（置顶）")
	}
	sec := s[strings.Index(s, "### v1.4.114"):]
	if i := strings.Index(sec[10:], "\n### v"); i >= 0 {
		sec = sec[:10+i]
	}
	for _, want := range []string{"订阅转换", "重复", "连接参数", "路径", "VMess", "Clash", "sing-box", "默认勾选"} {
		if !strings.Contains(sec, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.114 一节应提到：%s", want)
		}
	}
	tut, err := os.ReadFile("../TUTORIAL.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"面板版本现状以 **1.4.115** 为准",
		"重复判定按连接参数全相同计算",
		"同服务器同凭据但路径等参数不同的节点不算重复",
	} {
		if !strings.Contains(string(tut), want) {
			t.Fatalf("TUTORIAL.md 应提到：%s", want)
		}
	}
	idx, err := os.ReadFile("web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(idx), "重复判定按连接参数全相同计算") {
		t.Fatal("index.html 面板内教程应同步重复判定口径")
	}
	app, err := os.ReadFile("web/app.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"function scDupKey(", "function scQueryKey(", "function scStableKey(",
		"连接参数（传输方式、路径、域名、流控、安全参数等）全相同",
	} {
		if !strings.Contains(string(app), want) {
			t.Fatalf("app.js 应含：%s", want)
		}
	}
}
