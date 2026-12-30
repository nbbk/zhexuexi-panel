package main

// 面板 1.4.112：审计规则（全局域名拦截，预置默认禁用；1.4.117 起七条）。
//
//   - 首次启动种子写入七条预置规则（默认禁用、预置标记）；
//     删除后重启不复活；已有规则的老配置只补种子标记不注入。
//   - CRUD＋启停走管理员鉴权；校验：名称必填 ≤64、pattern
//     ≤512、总数 ≤200、domain 格式、regexp 可编译且不匹配
//     空域名，坏规则 400 中文报错。
//   - 下发：配置文档 audit_rules 只含启用规则（name/kind/
//     pattern），无启用规则时响应体省略该键；规则变更 bump
//     全部节点 ConfigVersion，ETag 随内容变化。
//   - 备份导出/恢复跟走（顶级字段 audit_rules＋种子标记）。

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestVersion1512(t *testing.T) {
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

func TestChangelog1512(t *testing.T) {
	b, err := os.ReadFile("../CHANGELOG.md")
	if err != nil {
		t.Fatalf("读 CHANGELOG 失败：%v", err)
	}
	s := string(b)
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
	for _, want := range []string{"审计规则", "audit_rules", "0.1.21", "预置", "一键启用", "纯 IP"} {
		if !strings.Contains(sec112, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.112 一节应仍提到：%s", want)
		}
	}
	if strings.Index(s, "### v1.4.112") > strings.Index(s, "### v1.4.111") {
		t.Fatal("CHANGELOG.md 里 v1.4.112 一节应在 v1.4.111 之上（历史）")
	}
	tut, err := os.ReadFile("../TUTORIAL.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"面板版本现状以 **1.4.118** 为准", "审计规则", "audit_rules", "0.1.21",
		"名称：Corel 软件联网检测域名拦截", "名称：QQ 管家域名拦截",
		"类型：regexp", "example.com", "BT 协议", "SPAM",
	} {
		if !strings.Contains(string(tut), want) {
			t.Fatalf("TUTORIAL.md 应提到：%s", want)
		}
	}
	readme, err := os.ReadFile("../README.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(readme), "审计规则") {
		t.Fatal("README.md 应提到审计规则并指向教程")
	}
	idx, err := os.ReadFile("web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`id="page-auditrules"`, "审计规则", "名称：Corel 软件联网检测域名拦截",
		"名称：360 服务域名拦截", "data-copy=", "BT 协议", "0.1.21",
	} {
		if !strings.Contains(string(idx), want) {
			t.Fatalf("index.html 应同步：%s", want)
		}
	}
	app, err := os.ReadFile("web/app.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"auditrules", "/api/v1/audit-rules", "h207", "一键启用", "0.1.21"} {
		if !strings.Contains(string(app), want) {
			t.Fatalf("app.js 应含：%s", want)
		}
	}
}

// presetPatterns1512 七条预置的期望 pattern（与契约逐字一致）。
var presetPatterns1512 = map[string]string{
	"preset-corel":          `(^|\.)(apps\.corel\.com|mc\.corel\.com|origin-mc\.corel\.com|iws\.corel\.com)$`,
	"preset-adobe":          `(^|\.)(genuine\.adobe\.com|adobegenuine\.com|gc\.adobe\.com|ic\.adobe\.io|cc-api-data\.adobe\.io|agsupdate\.adobe\.com|adobestats\.io)$|^gocart-web-prod-[a-z0-9-]+(\.[a-z0-9-]+)*\.elb\.amazonaws\.com$|^[a-z0-9]{10}\.adobe\.io$`,
	"preset-rhino":          `(.*\.|)(api\.mcneel|accounts\.rhino3d)\.(cn|com|work|net|xyz|app|org)`,
	"preset-baidu-location": `(api|ps|sv|offnavi|newvector|ulog\.imap|newloc|\.map)\.(baidu|n\.shifen)\.com`,
	"preset-360":            `(^|\.)(360\.cn|360\.com|so\.com)$`,
	"preset-xunlei":         `(^|\.)(xunlei\.com|sandai\.net)$`,
	"preset-qq-guanjia":     `(^|\.)(guanjia\.qq\.com|pc\.qq\.com)$`,
}

func TestAuditRulesPresetSeed1512(t *testing.T) {
	s := newTestSubServer(t)
	if !s.cfg.AuditRulesSeeded {
		t.Fatal("首次启动应置种子标记")
	}
	if len(s.cfg.AuditRules) != 7 {
		t.Fatalf("预置规则应 7 条，实际 %d：%+v", len(s.cfg.AuditRules), s.cfg.AuditRules)
	}
	for _, r := range s.cfg.AuditRules {
		want, ok := presetPatterns1512[r.ID]
		if !ok {
			t.Fatalf("未知预置 id %q", r.ID)
		}
		if r.Pattern != want {
			t.Fatalf("预置 %s pattern 不符：%q want %q", r.ID, r.Pattern, want)
		}
		if r.Kind != "regexp" || !r.Preset || r.Enabled {
			t.Fatalf("预置 %s 应 regexp/预置/默认禁用：%+v", r.ID, r)
		}
		if _, err := regexp.Compile(r.Pattern); err != nil {
			t.Fatalf("预置 %s 正则应可编译：%v", r.ID, err)
		}
	}
	// 落盘：config.json 里有规则与种子标记。
	cfgBytes, err := os.ReadFile(filepath.Join(s.env.PanelHome, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg PanelConfig
	if err := json.Unmarshal(cfgBytes, &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.AuditRules) != 7 || !cfg.AuditRulesSeeded || !cfg.AuditAdobePresetSeeded {
		t.Fatalf("落盘应含 7 条预置与种子标记：%d seeded=%v adobeSeeded=%v", len(cfg.AuditRules), cfg.AuditRulesSeeded, cfg.AuditAdobePresetSeeded)
	}
	// 删除一条预置后重读配置（模拟重启 loadConfig）不复活。
	h := s.routes()
	cookie := loginCookie144(t, h)
	if code, resp := doJSON1429(t, h, cookie, "DELETE", "/api/v1/audit-rules/preset-360", ""); code != 200 {
		t.Fatalf("删除预置应 200，实际 %d %v", code, resp)
	}
	s2 := &Server{env: s.env, cfgPath: s.cfgPath}
	if err := s2.loadConfig(); err != nil {
		t.Fatal(err)
	}
	if len(s2.cfg.AuditRules) != 6 || s2.findAuditRule("preset-360") != nil {
		t.Fatalf("删除的预置不应复活，实际 %d 条", len(s2.cfg.AuditRules))
	}
	// 已有规则但没种子标记（老配置手工写过）：只补标记不注入。
	s3 := &Server{cfg: PanelConfig{AuditRules: []AuditRule{{ID: "ar-x", Name: "自有", Kind: "domain", Pattern: "example.com"}}}}
	if !s3.seedAuditRules() || len(s3.cfg.AuditRules) != 1 || !s3.cfg.AuditRulesSeeded {
		t.Fatalf("已有规则时只补标记：%+v", s3.cfg.AuditRules)
	}
}

func TestAuditRulesCRUD1512(t *testing.T) {
	s := newTestSubServer(t)
	h := s.routes()
	cookie := loginCookie144(t, h)

	// 未登录 401（管理员鉴权沿现有）。
	if code, _ := doJSON1429(t, h, "", "GET", "/api/v1/audit-rules", ""); code != 401 {
		t.Fatalf("未登录列表应 401，实际 %d", code)
	}
	// 列表：七条预置，启用 0。
	code, resp := doJSON1429(t, h, cookie, "GET", "/api/v1/audit-rules", "")
	if code != 200 {
		t.Fatalf("列表应 200，实际 %d %v", code, resp)
	}
	rules, _ := resp["rules"].([]any)
	if len(rules) != 7 || resp["enabled_count"] != float64(0) || resp["agent_min_version"] != "0.1.21" {
		t.Fatalf("列表应 7 条预置/启用 0/agent 0.1.21：%v", resp)
	}
	// 新增 domain 规则：*.EXAMPLE.com. 规范化为 example.com。
	code, resp = doJSON1429(t, h, cookie, "POST", "/api/v1/audit-rules",
		`{"name":"拦截示例域名","description":"测试","kind":"domain","pattern":"*.EXAMPLE.com.","enabled":true}`)
	if code != 200 {
		t.Fatalf("新增应 200，实际 %d %v", code, resp)
	}
	id, _ := resp["id"].(string)
	if !strings.HasPrefix(id, "ar-") || resp["pattern"] != "example.com" || resp["preset"] != false {
		t.Fatalf("新增回包不对：%v", resp)
	}
	// 编辑改成 regexp 并停用。
	code, resp = doJSON1429(t, h, cookie, "PUT", "/api/v1/audit-rules/"+id,
		`{"name":"拦截示例域名2","description":"","kind":"regexp","pattern":"(^|\\.)example\\.com$","enabled":false}`)
	if code != 200 || resp["kind"] != "regexp" || resp["enabled"] != false {
		t.Fatalf("编辑应 200 且字段更新，实际 %d %v", code, resp)
	}
	// 启停接口。
	code, resp = doJSON1429(t, h, cookie, "PUT", "/api/v1/audit-rules/"+id+"/enabled", `{"enabled":true}`)
	if code != 200 || resp["enabled"] != true {
		t.Fatalf("启用应 200，实际 %d %v", code, resp)
	}
	// 预置一键启用走同一接口，预置标记保留。
	code, resp = doJSON1429(t, h, cookie, "PUT", "/api/v1/audit-rules/preset-corel/enabled", `{"enabled":true}`)
	if code != 200 || resp["enabled"] != true || resp["preset"] != true {
		t.Fatalf("预置一键启用应 200 且保留预置标记，实际 %d %v", code, resp)
	}
	// 编辑预置不丢预置标记，请求里伪造 preset 也不能把自定义规则变预置。
	code, resp = doJSON1429(t, h, cookie, "PUT", "/api/v1/audit-rules/"+id,
		`{"name":"拦截示例域名2","description":"","kind":"regexp","pattern":"(^|\\.)example\\.com$","enabled":true,"preset":true}`)
	if code != 200 || resp["preset"] != false {
		t.Fatalf("自定义规则 preset 应保持 false，实际 %d %v", code, resp)
	}
	// 不存在 404。
	if code, _ := doJSON1429(t, h, cookie, "PUT", "/api/v1/audit-rules/nope/enabled", `{"enabled":true}`); code != 404 {
		t.Fatalf("不存在启停应 404，实际 %d", code)
	}
	if code, _ := doJSON1429(t, h, cookie, "DELETE", "/api/v1/audit-rules/nope", ""); code != 404 {
		t.Fatalf("不存在删除应 404，实际 %d", code)
	}
	// 删除。
	if code, _ := doJSON1429(t, h, cookie, "DELETE", "/api/v1/audit-rules/"+id, ""); code != 200 {
		t.Fatalf("删除应 200，实际 %d", code)
	}
	if s.findAuditRule(id) != nil {
		t.Fatal("删除后不应再找到该规则")
	}
}

func TestAuditRulesValidation1512(t *testing.T) {
	s := newTestSubServer(t)
	h := s.routes()
	cookie := loginCookie144(t, h)
	bad := []struct{ name, body, want string }{
		{"名称空", `{"name":"","kind":"domain","pattern":"example.com"}`, "请填规则名称"},
		{"名称超长", `{"name":"` + strings.Repeat("名", 65) + `","kind":"domain","pattern":"example.com"}`, "最多 64"},
		{"描述超长", `{"name":"x","description":"` + strings.Repeat("描", 201) + `","kind":"domain","pattern":"example.com"}`, "最多 200"},
		{"类型非法", `{"name":"x","kind":"ip","pattern":"example.com"}`, "只能选域名后缀或正则"},
		{"pattern空", `{"name":"x","kind":"domain","pattern":""}`, "请填要拦截的域名"},
		{"pattern超长", `{"name":"x","kind":"regexp","pattern":"` + strings.Repeat("a", 513) + `"}`, "最多 512"},
		{"域名带协议", `{"name":"x","kind":"domain","pattern":"https://example.com"}`, "域名格式不对"},
		{"域名单段", `{"name":"x","kind":"domain","pattern":"example"}`, "域名格式不对"},
		{"域名纯IP", `{"name":"x","kind":"domain","pattern":"203.0.113.1"}`, "纯 IP"},
		{"域名下划线", `{"name":"x","kind":"domain","pattern":"a_b.example.com"}`, "域名格式不对"},
		{"正则坏", `{"name":"x","kind":"regexp","pattern":"([a-z"}`, "无法编译"},
		{"正则匹配空", `{"name":"x","kind":"regexp","pattern":".*"}`, "不能匹配空域名"},
		{"未知字段", `{"name":"x","kind":"domain","pattern":"example.com","bogus":1}`, "请求格式不对"},
	}
	for _, tc := range bad {
		code, resp := doJSON1429(t, h, cookie, "POST", "/api/v1/audit-rules", tc.body)
		if code != 400 {
			t.Fatalf("%s 应 400，实际 %d %v", tc.name, code, resp)
		}
		if msg, _ := resp["error"].(string); !strings.Contains(msg, tc.want) {
			t.Fatalf("%s 报错应含 %q，实际 %q", tc.name, tc.want, msg)
		}
	}
	// 总数上限 200：填满后新增 400。
	for len(s.cfg.AuditRules) < maxAuditRules {
		s.cfg.AuditRules = append(s.cfg.AuditRules, AuditRule{
			ID:   "ar-fill-" + strings.Repeat("x", len(s.cfg.AuditRules)%7) + "-" + string(rune('a'+len(s.cfg.AuditRules)%26)) + "-" + strings.TrimSpace(strings.Repeat("y", 1)) + "-" + jsonNumber(len(s.cfg.AuditRules)),
			Name: "填充", Kind: "domain", Pattern: "example.com",
		})
	}
	code, resp := doJSON1429(t, h, cookie, "POST", "/api/v1/audit-rules",
		`{"name":"超限","kind":"domain","pattern":"example.org"}`)
	if code != 400 {
		t.Fatalf("超上限应 400，实际 %d %v", code, resp)
	}
	if msg, _ := resp["error"].(string); !strings.Contains(msg, "上限") {
		t.Fatalf("超上限报错应提上限，实际 %q", msg)
	}
}

func jsonNumber(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// nodeConfig1512 直接调节点配置下发 handler，返回状态码、ETag 与解析后的响应体。
func nodeConfig1512(t *testing.T, s *Server, nodeID int64) (int, string, map[string]any) {
	t.Helper()
	req := httptest.NewRequest("GET", "/api/v1/node/config", nil)
	rec := httptest.NewRecorder()
	s.handleNodeBackendConfig(rec, req, nodeID)
	var resp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	return rec.Code, rec.Header().Get("ETag"), resp
}

func TestAuditRulesDispatchAndBump1512(t *testing.T) {
	s := newTestSubServer(t)
	h := s.routes()
	cookie := loginCookie144(t, h)
	// 两台节点，配置版本各记基线。
	s.nodes.mu.Lock()
	s.nodes.data.Nodes = []*BackendNode{
		{ID: 1, Name: "节点一", Address: "203.0.113.1", ConfigVersion: 5},
		{ID: 2, Name: "节点二", Address: "203.0.113.2", ConfigVersion: 7},
	}
	s.nodes.mu.Unlock()

	// 无启用规则：响应体省略 audit_rules 键。
	code, etag1, resp := nodeConfig1512(t, s, 1)
	if code != 200 {
		t.Fatalf("配置下发应 200，实际 %d %v", code, resp)
	}
	if _, ok := resp["audit_rules"]; ok {
		t.Fatalf("无启用规则时不应有 audit_rules 键：%v", resp["audit_rules"])
	}
	// 启用一条预置＋新增一条启用 domain 规则：两台节点版本都 bump。
	if code, r := doJSON1429(t, h, cookie, "PUT", "/api/v1/audit-rules/preset-xunlei/enabled", `{"enabled":true}`); code != 200 {
		t.Fatalf("启用预置应 200，实际 %d %v", code, r)
	}
	if code, r := doJSON1429(t, h, cookie, "POST", "/api/v1/audit-rules",
		`{"name":"拦截示例","kind":"domain","pattern":"example.com","enabled":true}`); code != 200 {
		t.Fatalf("新增启用规则应 200，实际 %d %v", code, r)
	}
	s.nodes.mu.Lock()
	v1, v2 := s.nodes.data.Nodes[0].ConfigVersion, s.nodes.data.Nodes[1].ConfigVersion
	s.nodes.mu.Unlock()
	if v1 != 7 || v2 != 9 {
		t.Fatalf("两次规则变更应各 bump 全部节点：v1=%d v2=%d（want 7/9）", v1, v2)
	}
	// 下发文档含 audit_rules，只含启用规则，元素只有 name/kind/pattern。
	code, etag2, resp := nodeConfig1512(t, s, 1)
	if code != 200 {
		t.Fatalf("配置下发应 200，实际 %d", code)
	}
	if etag2 == etag1 {
		t.Fatal("规则启用后 ETag 应变化")
	}
	rawRules, ok := resp["audit_rules"].([]any)
	if !ok || len(rawRules) != 2 {
		t.Fatalf("audit_rules 应含 2 条启用规则，实际 %v", resp["audit_rules"])
	}
	for _, rr := range rawRules {
		m, _ := rr.(map[string]any)
		if len(m) != 3 || m["name"] == "" || m["kind"] == "" || m["pattern"] == "" {
			t.Fatalf("下发元素应只有 name/kind/pattern：%v", m)
		}
	}
	// doc 结构体口径：enabledAuditRuleDocs 只含启用，ETag 含内容哈希。
	doc := s.nodes.configDocOf(s.nodes.data.Nodes[0], nil)
	doc.AuditRules = s.enabledAuditRuleDocs()
	if len(doc.AuditRules) != 2 {
		t.Fatalf("doc 应含 2 条启用规则，实际 %+v", doc.AuditRules)
	}
	b, _ := json.Marshal(doc)
	if !strings.Contains(string(b), `"audit_rules"`) {
		t.Fatal("doc JSON 应含 audit_rules 字段")
	}
	// 停用全部启用规则后 audit_rules 键再次省略，ETag 再变。
	if code, _ := doJSON1429(t, h, cookie, "PUT", "/api/v1/audit-rules/preset-xunlei/enabled", `{"enabled":false}`); code != 200 {
		t.Fatal("停用预置应 200")
	}
	for _, r := range s.cfg.AuditRules {
		if r.Enabled {
			if code, _ := doJSON1429(t, h, cookie, "PUT", "/api/v1/audit-rules/"+r.ID+"/enabled", `{"enabled":false}`); code != 200 {
				t.Fatalf("停用 %s 应 200", r.ID)
			}
		}
	}
	_, etag3, resp := nodeConfig1512(t, s, 1)
	if _, ok := resp["audit_rules"]; ok {
		t.Fatal("全部停用后不应有 audit_rules 键")
	}
	if etag3 == etag2 {
		t.Fatal("规则停用后 ETag 应变化")
	}
}

func TestAuditRulesBackup1512(t *testing.T) {
	s := newTestSubServer(t)
	h := s.routes()
	cookie := loginCookie144(t, h)
	if err := os.WriteFile(filepath.Join(s.env.RealmDir, "config.toml"),
		[]byte("[[endpoints]]\nlisten = \"0.0.0.0:24443\"\nremote = \"203.0.113.1:24443\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, r := doJSON1429(t, h, cookie, "PUT", "/api/v1/audit-rules/preset-360/enabled", `{"enabled":true}`); code != 200 {
		t.Fatalf("启用预置应 200，实际 %d %v", code, r)
	}
	raw, _ := json.Marshal(s.exportData())
	var exported map[string]any
	_ = json.Unmarshal(raw, &exported)
	items, _ := exported["audit_rules"].([]any)
	if len(items) != 7 || exported["audit_rules_seeded"] != true || exported["audit_adobe_preset_seeded"] != true {
		t.Fatalf("备份导出应含 7 条 audit_rules 与种子标记：%v %v %v", len(items), exported["audit_rules_seeded"], exported["audit_adobe_preset_seeded"])
	}
	var p importPayload
	_ = json.Unmarshal(raw, &p)
	dst := newTestSubServer(t)
	// 目标面板先删光规则，恢复后应整体读回（含启用状态与种子标记）。
	dst.cfg.AuditRules = nil
	if _, fail := dst.applyImportPayload(p, importApplyOpts{
		preBackupLabel: "测试", auditAction: "测试恢复", auditDetail: "审计规则备份恢复测试",
		restartWarnPrefix: "导入成功，但重启失败：", user: "test",
	}); fail != nil {
		t.Fatalf("恢复应成功，实际失败：%v", fail)
	}
	if len(dst.cfg.AuditRules) != 7 || !dst.cfg.AuditRulesSeeded || !dst.cfg.AuditAdobePresetSeeded {
		t.Fatalf("恢复后应 7 条规则＋种子标记，实际 %d seeded=%v adobeSeeded=%v", len(dst.cfg.AuditRules), dst.cfg.AuditRulesSeeded, dst.cfg.AuditAdobePresetSeeded)
	}
	if r := dst.findAuditRule("preset-360"); r == nil || !r.Enabled || !r.Preset {
		t.Fatalf("恢复后 preset-360 应启用且预置：%+v", r)
	}
}
