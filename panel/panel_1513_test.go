package main

// 面板 1.4.113：中转 realm 锁定 v2.9.6＋自家镜像＋SHA256 校验；
// 审计记录（命中审计规则的域名记录）。
//
//   - install.sh 不再查上游 latest，默认锁定版从面板仓
//     Release（v1.4.113）镜像下载，五候选资产哈希写死，
//     校验失败试下一个、全失败明确报错。
//   - REALM_VERSION 覆盖其他版本保留：走上游、无校验并提示。
//   - 已存在复用、候选顺序、DRY_RUN 行为不变。
//   - 审计记录：上报 audit_hits 落盘 audit_records.json；
//     归属按 connections 同口径解析，空串/坏格式/用户不
//     存在记未归属，绝不记错人。防爆盘：最近 5000 条滚
//     动淘汰最旧、文件约 2MiB 上限、每报最多 500 条、
//     字段截断（规则名≤64、域名≤253、count 钳制、时间
//     钳制）。API：分页（每页 10/20/50/100）/搜索/按时
//     间与次数排序、清空（DELETE 与 POST clear），会话
//     认证。老 agent 无 audit_hits 字段不报错；畸形整段
//     丢弃不影响流量字段解码。

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestVersion1513(t *testing.T) {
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

func TestChangelog1513(t *testing.T) {
	b, err := os.ReadFile("../CHANGELOG.md")
	if err != nil {
		t.Fatalf("读 CHANGELOG 失败：%v", err)
	}
	s := string(b)
	if !strings.Contains(s, "### v1.4.113") {
		t.Fatal("CHANGELOG.md 里应有 ### v1.4.113 一节")
	}
	if strings.Index(s, "### v1.4.113") > strings.Index(s, "### v1.4.112") {
		t.Fatal("CHANGELOG.md 里 v1.4.113 一节应在 v1.4.112 之上（置顶）")
	}
	sec := s[strings.Index(s, "### v1.4.113"):]
	if i := strings.Index(sec[10:], "\n### v"); i >= 0 {
		sec = sec[:10+i]
	}
	for _, want := range []string{"realm", "镜像", "SHA256", "v2.9.6", "REALM_VERSION", "MIT", "审计记录", "audit_hits", "5000", "未归属", "清空"} {
		if !strings.Contains(sec, want) {
			t.Fatalf("CHANGELOG.md 的 v1.4.113 一节应提到：%s", want)
		}
	}
	tut, err := os.ReadFile("../TUTORIAL.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"面板版本现状以 **1.4.113** 为准", "realm 版本锁定为 v2.9.6",
		"镜像下载并校验 SHA256", "REALM_VERSION",
		"审计记录", "audit_hits", "5000", "未归属", "只记录命中审计规则的域名",
	} {
		if !strings.Contains(string(tut), want) {
			t.Fatalf("TUTORIAL.md 应提到：%s", want)
		}
	}
	readme, err := os.ReadFile("../README.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(readme), "realm 锁定 v2.9.6") {
		t.Fatal("README.md 应提到 realm 锁定 v2.9.6 并指向教程")
	}
	if !strings.Contains(string(readme), "审计记录") || !strings.Contains(string(readme), "TUTORIAL.md") {
		t.Fatal("README.md 应提到审计记录并指向教程")
	}
	idx, err := os.ReadFile("web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`id="audit-records-body"`, `id="audit-records-search"`,
		`id="audit-records-sort"`, `id="audit-records-clear"`,
		"审计记录（1.4.113 起）", "5000", "未归属",
	} {
		if !strings.Contains(string(idx), want) {
			t.Fatalf("index.html 应同步：%s", want)
		}
	}
	app, err := os.ReadFile("web/app.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"/api/v1/audit-records", "h210", "loadAuditRecords",
		"clearAuditRecords", "未归属", "清空后无法恢复",
	} {
		if !strings.Contains(string(app), want) {
			t.Fatalf("app.js 应含：%s", want)
		}
	}
	notice, err := os.ReadFile("../NOTICE.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"realm", "MIT License", "zhboner", "v2.9.6"} {
		if !strings.Contains(string(notice), want) {
			t.Fatalf("NOTICE.md 应提到：%s", want)
		}
	}
}

func TestInstallRealmMirror1513(t *testing.T) {
	b, err := os.ReadFile("../install.sh")
	if err != nil {
		t.Fatalf("读 install.sh 失败：%v", err)
	}
	s := string(b)
	for _, want := range []string{
		`REALM_LOCKED_VERSION="v2.9.6"`,
		`REALM_VERSION="${REALM_VERSION:-$REALM_LOCKED_VERSION}"`,
		"https://github.com/nbbk/zhexuexi-panel/releases/download/v1.4.113",
		"REALM_MIRROR_BASE",
		"SHA256 校验通过",
		"SHA256 校验失败",
		"无 SHA256 校验",
		// 五候选资产与写死哈希（镜像时算定）
		"realm-x86_64-unknown-linux-gnu.tar.gz) _expect=\"b9efc8ccbab5c9f0602ab5ba0a2e00311e7b773944533a8373c00811fb6a1a6b\"",
		"realm-x86_64-unknown-linux-gnu-glibc2.28.tar.gz) _expect=\"a85652b940fa23bf08fd29582e33e87ea9c940a71bcc7d21df9c0bd03f351149\"",
		"realm-x86_64-unknown-linux-musl.tar.gz) _expect=\"b1cc335547bea8bb2a88178bef12ec7f2363e36200e7ea1d4e1e67627929bf65\"",
		"realm-aarch64-unknown-linux-gnu.tar.gz) _expect=\"4b6c059df67a3161369df3133e5ea9e4bd266185c634ccc8990cd5bb8d271786\"",
		"realm-aarch64-unknown-linux-gnu-glibc2.28.tar.gz) _expect=\"0e277d58df7a9ee9eaca1277223b54b29b1af27a1fad04ae83c7b938d451c5f8\"",
		// 既有行为保留：已存在复用、候选顺序、DRY_RUN
		"直接复用，不重复下载",
		`CANDIDATES="realm-${ASSET_ARCH}-unknown-linux-gnu.tar.gz realm-${ASSET_ARCH}-unknown-linux-gnu-glibc2.28.tar.gz"`,
		"[dry-run] 跳过安装二进制到 /usr/local/bin",
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("install.sh 应包含：%s", want)
		}
	}
	for _, banned := range []string{
		"api.github.com/repos/zhboner/realm/releases/latest",
		"取 latest 失败",
	} {
		if strings.Contains(s, banned) {
			t.Fatalf("install.sh 不应再包含：%s", banned)
		}
	}
}

// newAuditRecordTestServer 带一个订阅用户与一个独立合并订阅
// 的测试面板（归属解析用）。
func newAuditRecordTestServer(t *testing.T) *Server {
	t.Helper()
	s := newTestSubServer(t)
	s.cfg.SubUsers = append(s.cfg.SubUsers, SubUser{ID: "su-aaaaaaaaaaaa", Name: "甲用户", Username: "usera"})
	s.cfg.IndependentMergedSubs = append(s.cfg.IndependentMergedSubs, IndependentMergedSub{ID: "ms-bbbbbbbbbbbb", Name: "合并乙"})
	return s
}

func TestAuditHitsIngest1513(t *testing.T) {
	s := newAuditRecordTestServer(t)
	node := &BackendNode{ID: 7, Name: "节点甲"}
	now := time.Now()
	raw := json.RawMessage(fmt.Sprintf(`[
		{"user_key":"subuser:su-aaaaaaaaaaaa","rule_name":"规则一","domain":"WWW.Example.COM","count":3,"first_seen_at":%d,"last_seen_at":%d},
		{"user_key":"indmerged:ms-bbbbbbbbbbbb","rule_name":"规则二","domain":"a.example.org","count":1,"first_seen_at":%d,"last_seen_at":%d},
		{"user_key":"","rule_name":"规则一","domain":"b.example.net","count":2,"first_seen_at":%d,"last_seen_at":%d},
		{"user_key":"subuser:su-不存在","rule_name":"规则一","domain":"c.example.net","count":2,"first_seen_at":%d,"last_seen_at":%d},
		{"user_key":"乱写的","rule_name":"规则一","domain":"d.example.net","count":2,"first_seen_at":%d,"last_seen_at":%d},
		{"user_key":"subuser:su-aaaaaaaaaaaa","rule_name":"规则一","domain":"","count":2},
		{"user_key":"subuser:su-aaaaaaaaaaaa","rule_name":"规则一","domain":"e.example.net","count":0}
	]`, now.Unix()-120, now.Unix()-60, now.Unix()-60, now.Unix()-30,
		now.Unix()-60, now.Unix()-30, now.Unix()-60, now.Unix()-30, now.Unix()-60, now.Unix()-30))
	if n := s.ingestNodeAuditHits(raw, node, now); n != 5 {
		t.Fatalf("应登记 5 条（空域名/count=0 跳过），实际 %d", n)
	}
	recs := s.auditRecords.snapshot()
	if len(recs) != 5 {
		t.Fatalf("应有 5 条记录，实际 %d", len(recs))
	}
	// 归属：订阅用户与独立合并订阅记对人；其余未归属。
	if recs[0].UserID != "subuser:su-aaaaaaaaaaaa" || recs[0].UserName != "甲用户" {
		t.Fatalf("订阅用户归属不对：%+v", recs[0])
	}
	if recs[0].Domain != "www.example.com" || recs[0].Count != 3 || recs[0].NodeID != 7 || recs[0].NodeName != "节点甲" {
		t.Fatalf("记录字段不对：%+v", recs[0])
	}
	if recs[1].UserID != "indmerged:ms-bbbbbbbbbbbb" || recs[1].UserName != "合并乙" {
		t.Fatalf("独立合并订阅归属不对：%+v", recs[1])
	}
	for _, r := range recs[2:] {
		if r.UserID != "" || r.UserName != "" {
			t.Fatalf("空串/不存在/坏格式应记未归属，绝不记错人：%+v", r)
		}
	}
	// ID 自增从 1 起。
	for i, r := range recs {
		if r.ID != int64(i+1) {
			t.Fatalf("ID 应自增：%+v", r)
		}
	}
	// 落盘：audit_records.json 存在且能重读（模拟重启）。
	s.auditRecords.flush()
	path := filepath.Join(s.env.PanelHome, "audit_records.json")
	_, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("审计记录应落盘 %s：%v", path, err)
	}
	st2 := newAuditRecordStore(path)
	if got := st2.snapshot(); len(got) != 5 || got[0].UserName != "甲用户" {
		t.Fatalf("重读落盘记录不对：%+v", got)
	}
	if st2.nextID != 6 {
		t.Fatalf("重读后 NextID 应为 6，实际 %d", st2.nextID)
	}
}

func TestAuditHitsTruncateClamp1513(t *testing.T) {
	s := newAuditRecordTestServer(t)
	node := &BackendNode{ID: 7, Name: strings.Repeat("节", 100)}
	now := time.Now()
	longRule := strings.Repeat("规", 100)
	longDomain := strings.Repeat("a", 300) + ".example.com"
	raw := json.RawMessage(fmt.Sprintf(
		`[{"user_key":"","rule_name":%q,"domain":%q,"count":999999999,"first_seen_at":%d,"last_seen_at":%d}]`,
		longRule, longDomain, now.Unix()+86400*365, 1))
	if n := s.ingestNodeAuditHits(raw, node, now); n != 1 {
		t.Fatalf("应登记 1 条，实际 %d", n)
	}
	r := s.auditRecords.snapshot()[0]
	if len([]rune(r.RuleName)) != 64 {
		t.Fatalf("规则名应截断 64 字，实际 %d", len([]rune(r.RuleName)))
	}
	if len(r.Domain) != 253 {
		t.Fatalf("域名应截断 253 字符，实际 %d", len(r.Domain))
	}
	if r.Count != auditHitMaxCount {
		t.Fatalf("count 应钳制 %d，实际 %d", auditHitMaxCount, r.Count)
	}
	if len([]rune(r.NodeName)) != 64 {
		t.Fatalf("节点名应截断 64 字，实际 %d", len([]rune(r.NodeName)))
	}
	// 时间钳制：未来一年钳到收到时刻，远古钳到 30 天前，
	// 且 first<=last（钳制后 first>last 时 first=last）。
	if r.LastSeenAt < now.Unix()-30*24*3600 || r.LastSeenAt > now.Unix() {
		t.Fatalf("last_seen_at 应钳制在合理窗口：%d now=%d", r.LastSeenAt, now.Unix())
	}
	if r.FirstSeenAt > r.LastSeenAt {
		t.Fatalf("first 不应晚于 last：%+v", r)
	}
	// 每报最多 500 条截断。
	hits := make([]nodeTrafficAuditHit, 600)
	for i := range hits {
		hits[i] = nodeTrafficAuditHit{Domain: fmt.Sprintf("h%d.example.com", i), Count: 1}
	}
	raw2, _ := json.Marshal(hits)
	if n := s.ingestNodeAuditHits(raw2, node, now); n != auditHitMaxPerReport {
		t.Fatalf("每报应截断 %d 条，实际 %d", auditHitMaxPerReport, n)
	}
}

func TestAuditRecordsRolling1513(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit_records.json")
	st := newAuditRecordStore(path)
	// 灌 5200 条（分批，模拟多报）：只留最近 5000，最旧淘汰。
	for batch := 0; batch < 52; batch++ {
		recs := make([]AuditRecord, 100)
		for i := range recs {
			recs[i] = AuditRecord{NodeID: 1, Domain: fmt.Sprintf("d%d.example.com", batch*100+i), Count: 1}
		}
		st.appendBatch(recs)
	}
	st.flush()
	recs := st.snapshot()
	if len(recs) != auditRecordMaxRecords {
		t.Fatalf("应滚动保留 %d 条，实际 %d", auditRecordMaxRecords, len(recs))
	}
	if recs[0].ID != 201 || recs[len(recs)-1].ID != 5200 {
		t.Fatalf("应淘汰最旧 200 条：首 %d 尾 %d", recs[0].ID, recs[len(recs)-1].ID)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() > auditRecordMaxFileBytes {
		t.Fatalf("文件应 ≤%d 字节，实际 %d", auditRecordMaxFileBytes, fi.Size())
	}
	// 大字段灌满：条数未超但文件超 2MiB 时按大小淘汰。
	st2 := newAuditRecordStore(filepath.Join(t.TempDir(), "audit_records.json"))
	big := make([]AuditRecord, 500)
	for i := range big {
		big[i] = AuditRecord{
			NodeID: 1, NodeName: strings.Repeat("节", 64),
			UserID: "subuser:su-aaaaaaaaaaaa", UserName: strings.Repeat("用", 64),
			RuleName: strings.Repeat("规", 64),
			Domain:   strings.Repeat("a", 240) + ".example.com", Count: 1,
		}
	}
	for i := 0; i < 10; i++ {
		st2.appendBatch(big)
	}
	st2.flush()
	fi2, err := os.Stat(st2.path)
	if err != nil {
		t.Fatal(err)
	}
	if fi2.Size() > auditRecordMaxFileBytes {
		t.Fatalf("大字段文件应 ≤%d 字节，实际 %d（%d 条）", auditRecordMaxFileBytes, fi2.Size(), len(st2.snapshot()))
	}
	if len(st2.snapshot()) >= 5000 {
		t.Fatalf("大小超限应淘汰到 5000 以下，实际 %d 条", len(st2.snapshot()))
	}
}

func TestAuditRecordsAPI1513(t *testing.T) {
	s := newAuditRecordTestServer(t)
	h := s.routes()
	cookie := loginTestCookie(t, h)
	node := &BackendNode{ID: 7, Name: "节点甲"}
	now := time.Now()
	// 25 条：甲用户 10、未归属 15，次数与时间可区分排序。
	var hits []nodeTrafficAuditHit
	for i := 0; i < 25; i++ {
		hit := nodeTrafficAuditHit{
			RuleName: "规则一", Domain: fmt.Sprintf("d%02d.example.com", i),
			Count: int64(i + 1), FirstSeenAt: now.Unix() - int64(1000-i*10), LastSeenAt: now.Unix() - int64(1000-i*10),
		}
		if i < 10 {
			hit.UserKey = "subuser:su-aaaaaaaaaaaa"
		}
		hits = append(hits, hit)
	}
	raw, _ := json.Marshal(hits)
	if n := s.ingestNodeAuditHits(raw, node, now); n != 25 {
		t.Fatalf("应登记 25 条，实际 %d", n)
	}
	// 未登录 401。
	if code, _ := doJSON1429(t, h, "", "GET", "/api/v1/audit-records", ""); code != 401 {
		t.Fatalf("未登录应 401，实际 %d", code)
	}
	// 默认：时间从新到旧，每页 20。
	code, resp := doJSON1429(t, h, cookie, "GET", "/api/v1/audit-records", "")
	if code != 200 || resp["total"] != float64(25) || resp["page_size"] != float64(20) || resp["total_pages"] != float64(2) {
		t.Fatalf("默认列表不对：%d %v", code, resp)
	}
	records, _ := resp["records"].([]any)
	if len(records) != 20 {
		t.Fatalf("第一页应 20 条，实际 %d", len(records))
	}
	first, _ := records[0].(map[string]any)
	if first["domain"] != "d24.example.com" || first["unattributed"] != true {
		t.Fatalf("默认应时间最新在前：%v", first)
	}
	// 第 2 页 5 条；越界页钳到最后一页。
	code, resp = doJSON1429(t, h, cookie, "GET", "/api/v1/audit-records?page=99&page_size=10", "")
	records, _ = resp["records"].([]any)
	if code != 200 || resp["page"] != float64(3) || len(records) != 5 {
		t.Fatalf("越界页应钳到第 3 页 5 条：%d page=%v n=%d", code, resp["page"], len(records))
	}
	// 每页条数只认 10/20/50/100，其余按 20。
	_, resp = doJSON1429(t, h, cookie, "GET", "/api/v1/audit-records?page_size=30", "")
	if resp["page_size"] != float64(20) {
		t.Fatalf("page_size=30 应按 20，实际 %v", resp["page_size"])
	}
	_, resp = doJSON1429(t, h, cookie, "GET", "/api/v1/audit-records?page_size=100", "")
	if resp["page_size"] != float64(100) {
		t.Fatalf("page_size=100 应生效，实际 %v", resp["page_size"])
	}
	// 搜索：用户/未归属/域名/规则/节点。
	for q, want := range map[string]float64{
		"甲用户": 10, "未归属": 15, "d07.example": 1, "规则一": 25, "节点甲": 25, "不存在的": 0,
	} {
		_, resp = doJSON1429(t, h, cookie, "GET", "/api/v1/audit-records?q="+q, "")
		if resp["total"] != want {
			t.Fatalf("搜索 %q 应 %v 条，实际 %v", q, want, resp["total"])
		}
	}
	// 排序：次数从多到少 / 从少到多 / 时间从旧到新。
	_, resp = doJSON1429(t, h, cookie, "GET", "/api/v1/audit-records?sort=count_desc&page_size=10", "")
	records, _ = resp["records"].([]any)
	if records[0].(map[string]any)["count"] != float64(25) {
		t.Fatalf("count_desc 首条应 25 次：%v", records[0])
	}
	_, resp = doJSON1429(t, h, cookie, "GET", "/api/v1/audit-records?sort=count_asc&page_size=10", "")
	records, _ = resp["records"].([]any)
	if records[0].(map[string]any)["count"] != float64(1) {
		t.Fatalf("count_asc 首条应 1 次：%v", records[0])
	}
	_, resp = doJSON1429(t, h, cookie, "GET", "/api/v1/audit-records?sort=time_asc&page_size=10", "")
	records, _ = resp["records"].([]any)
	if records[0].(map[string]any)["domain"] != "d00.example.com" {
		t.Fatalf("time_asc 首条应最旧：%v", records[0])
	}
	// 坏 sort 按默认。
	_, resp = doJSON1429(t, h, cookie, "GET", "/api/v1/audit-records?sort=bogus", "")
	if resp["sort"] != "time_desc" {
		t.Fatalf("坏 sort 应按 time_desc，实际 %v", resp["sort"])
	}
	// 清空：DELETE，未登录 401；清空后列表空、ID 不复用。
	if code, _ := doJSON1429(t, h, "", "DELETE", "/api/v1/audit-records", ""); code != 401 {
		t.Fatalf("未登录清空应 401，实际 %d", code)
	}
	code, resp = doJSON1429(t, h, cookie, "DELETE", "/api/v1/audit-records", "")
	if code != 200 || resp["cleared"] != float64(25) {
		t.Fatalf("清空应 200 且 cleared=25：%d %v", code, resp)
	}
	_, resp = doJSON1429(t, h, cookie, "GET", "/api/v1/audit-records", "")
	if resp["total"] != float64(0) {
		t.Fatalf("清空后应 0 条，实际 %v", resp["total"])
	}
	s.ingestNodeAuditHits(json.RawMessage(`[{"domain":"new.example.com","count":1}]`), node, now)
	if got := s.auditRecords.snapshot(); len(got) != 1 || got[0].ID != 26 {
		t.Fatalf("清空后 ID 不应复用（应 26）：%+v", got)
	}
	// POST clear 别名同样清空。
	code, resp = doJSON1429(t, h, cookie, "POST", "/api/v1/audit-records/clear", "")
	if code != 200 || resp["cleared"] != float64(1) {
		t.Fatalf("POST clear 应清空 1 条：%d %v", code, resp)
	}
}

func TestAuditHitsOldAgent1513(t *testing.T) {
	s := newAuditRecordTestServer(t)
	node := &BackendNode{ID: 7, Name: "节点甲"}
	now := time.Now()
	// 老 agent 不带 audit_hits：整包严格解码不报错，登记 0 条。
	body := `{"node_id":7,"window_start":100,"window_end":160,"users":[{"user_key":"subuser:su-aaaaaaaaaaaa","up":10,"down":20,"inbound_tag":"reality-443"}]}`
	req := httptest.NewRequest("POST", "/api/v1/node/traffic", strings.NewReader(body))
	var rep nodeTrafficReport
	if err := decodeJSON(req, &rep); err != nil {
		t.Fatalf("老 agent 无 audit_hits 不应解码失败：%v", err)
	}
	if n := s.ingestNodeAuditHits(rep.AuditHits, node, now); n != 0 {
		t.Fatalf("无字段应登记 0 条，实际 %d", n)
	}
	// 新 agent 带 audit_hits：严格解码接受该字段。
	body2 := fmt.Sprintf(`{"node_id":7,"window_start":100,"window_end":160,"users":[],"audit_hits":[{"user_key":"","rule_name":"规则一","domain":"x.example.com","count":2,"first_seen_at":%d,"last_seen_at":%d}]}`,
		now.Unix()-60, now.Unix()-30)
	req2 := httptest.NewRequest("POST", "/api/v1/node/traffic", strings.NewReader(body2))
	var rep2 nodeTrafficReport
	if err := decodeJSON(req2, &rep2); err != nil {
		t.Fatalf("带 audit_hits 应解码通过：%v", err)
	}
	if n := s.ingestNodeAuditHits(rep2.AuditHits, node, now); n != 1 {
		t.Fatalf("带字段应登记 1 条，实际 %d", n)
	}
	// 畸形 audit_hits 整段丢弃，不拖垮流量字段。
	body3 := `{"node_id":7,"window_start":100,"window_end":160,"users":[{"user_key":"subuser:su-aaaaaaaaaaaa","up":10,"down":20}],"audit_hits":"oops"}`
	req3 := httptest.NewRequest("POST", "/api/v1/node/traffic", strings.NewReader(body3))
	var rep3 nodeTrafficReport
	if err := decodeJSON(req3, &rep3); err != nil {
		t.Fatalf("audit_hits 畸形不应让整包解码失败：%v", err)
	}
	if len(rep3.Users) != 1 || rep3.Users[0].Up != 10 {
		t.Fatalf("流量字段应照常解码：%+v", rep3.Users)
	}
	if n := s.ingestNodeAuditHits(rep3.AuditHits, node, now); n != 0 {
		t.Fatalf("畸形字段应丢弃，实际登记 %d", n)
	}
	if n := s.ingestNodeAuditHits(json.RawMessage(`[{"user_key":123}]`), node, now); n != 0 {
		t.Fatalf("条目类型畸形应丢弃，实际登记 %d", n)
	}
}
