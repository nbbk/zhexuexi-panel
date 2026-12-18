package main

// ---------- 审计记录（v1.4.113） ----------
//
// agent 随现有约 60 秒流量上报带 audit_hits 字段（元素
// {user_key, rule_name, domain, count, first_seen_at,
// last_seen_at}，时间为 unix 秒，user_key 可为空串表示未
// 归属），面板把命中审计规则的域名记成审计记录，在审计
// 规则页「审计记录」区展示。只记命中审计域名的连接，不记
// 普通访问。
//
// 硬口径（防爆盘）：
//   - 独立文件 PANEL_HOME/audit_records.json（600，原子写，
//     与 user_connections.json 同款口径），不进 config.json、
//     不随整机备份走（记录是运行数据，恢复配置不带记录）。
//   - 上限最近 5000 条滚动淘汰最旧；序列化后文件大小上限
//     约 2MiB，超限继续淘汰最旧直到落回上限内。
//   - 每报最多收 500 条，超出截断；单条字段截断：规则名
//     ≤64 字、域名 ≤253 字符、count 钳制 1–100000、时间
//     钳制在合理窗口内（见 clampAuditHitTime）。
//   - 写入批量落盘：一次上报一批、一次原子写；2 秒内连续
//     上报合并（节流），脏数据在下一次上报或读取/清空前
//     刷盘，不新增后台任务与轮询。
//   - 归属按 connections 同口径解析 user_key
//     （parseBackendTrafficUserKey）：解析成功且用户存在才
//     记用户 ID/名；空串、格式不对、用户不存在一律记未
//     归属，绝不记错人。
//   - audit_hits 用 json.RawMessage 单独解码（与
//     connections 同款）：畸形整段丢弃，流量记账与健康
//     上报不受影响；老 agent 不带该字段照常。
//   - 重复流量窗口（dup）不重复记审计记录：同一窗口的
//     命中次数只算一次，与流量去重同口径。

import (
	"encoding/json"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	// auditRecordMaxRecords 保留上限：最近 5000 条滚动淘汰最旧。
	auditRecordMaxRecords = 5000
	// auditRecordMaxFileBytes 文件大小上限约 2MiB，超限淘汰最旧。
	auditRecordMaxFileBytes = 2 << 20
	// auditHitMaxPerReport 每报最多收的命中条数，超出截断。
	auditHitMaxPerReport = 500
	// auditHitMaxCount 单条次数钳制上限。
	auditHitMaxCount = 100000
	// auditRecordSaveMinInterval 落盘节流：2 秒内连续上报合并写。
	auditRecordSaveMinInterval = 2 * time.Second
)

// nodeTrafficAuditHit agent 上报的一条审计命中（契约形状，
// 与 agent 侧已定，勿改字段名）。
type nodeTrafficAuditHit struct {
	UserKey     string `json:"user_key"`
	RuleName    string `json:"rule_name"`
	Domain      string `json:"domain"`
	Count       int64  `json:"count"`
	FirstSeenAt int64  `json:"first_seen_at"`
	LastSeenAt  int64  `json:"last_seen_at"`
}

// AuditRecord 一条审计记录（落盘形状）。UserID/UserName 为空
// = 未归属。ID 自增，清空后不复用。
type AuditRecord struct {
	ID          int64  `json:"id"`
	NodeID      int64  `json:"node_id"`
	NodeName    string `json:"node_name,omitempty"`
	UserID      string `json:"user_id,omitempty"`   // user_key（subuser:su-… / indmerged:ms-…），空 = 未归属
	UserName    string `json:"user_name,omitempty"` // 命中时刻的用户显示名，空 = 未归属
	RuleName    string `json:"rule_name,omitempty"`
	Domain      string `json:"domain"`
	Count       int64  `json:"count"`
	FirstSeenAt int64  `json:"first_seen_at"` // unix 秒
	LastSeenAt  int64  `json:"last_seen_at"`  // unix 秒
	ReceivedAt  int64  `json:"received_at"`   // 面板收到上报时刻，unix 秒
}

// auditRecordFile audit_records.json 的落盘形状。
type auditRecordFile struct {
	NextID  int64         `json:"next_id"`
	Records []AuditRecord `json:"records"`
}

// auditRecordStore 审计记录存储（PANEL_HOME/audit_records.json）。
// 文件损坏降级为空表（不拦启动、不影响其余功能）。
type auditRecordStore struct {
	mu       sync.Mutex
	path     string
	nextID   int64
	records  []AuditRecord // 按 ID 升序（旧→新）
	dirty    bool
	lastSave time.Time
}

func newAuditRecordStore(path string) *auditRecordStore {
	st := &auditRecordStore{path: path, nextID: 1, records: []AuditRecord{}}
	if b, err := os.ReadFile(path); err == nil {
		var f auditRecordFile
		if json.Unmarshal(b, &f) == nil {
			st.records = f.Records
			st.nextID = f.NextID
		}
	}
	if st.records == nil {
		st.records = []AuditRecord{}
	}
	// 存量自愈：按 ID 排序、NextID 不小于最大 ID+1、超限淘汰。
	sort.Slice(st.records, func(i, j int) bool { return st.records[i].ID < st.records[j].ID })
	for _, r := range st.records {
		if r.ID >= st.nextID {
			st.nextID = r.ID + 1
		}
	}
	if st.nextID < 1 {
		st.nextID = 1
	}
	st.trimLocked()
	return st
}

// trimLocked 滚动淘汰：先按条数上限（5000）淘汰最旧，再按
// 序列化大小上限（约 2MiB）淘汰最旧直到落回上限内。
func (st *auditRecordStore) trimLocked() {
	if len(st.records) > auditRecordMaxRecords {
		st.records = append([]AuditRecord{}, st.records[len(st.records)-auditRecordMaxRecords:]...)
	}
	for len(st.records) > 0 {
		b, err := json.Marshal(auditRecordFile{NextID: st.nextID, Records: st.records})
		if err != nil || len(b) <= auditRecordMaxFileBytes {
			return
		}
		// 一次淘汰一批（超限比例估算，至少 1 条），避免逐条重序列化。
		drop := len(st.records) * (len(b) - auditRecordMaxFileBytes) / len(b)
		if drop < 1 {
			drop = 1
		}
		if drop > len(st.records) {
			drop = len(st.records)
		}
		st.records = append([]AuditRecord{}, st.records[drop:]...)
	}
}

func (st *auditRecordStore) saveLocked() {
	b, err := json.Marshal(auditRecordFile{NextID: st.nextID, Records: st.records})
	if err != nil {
		return
	}
	if writeFileAtomic(st.path, b, 0o600) == nil {
		st.dirty = false
		st.lastSave = time.Now()
	}
}

// maybeSaveLocked 节流落盘：距上次落盘不足最小间隔时只标脏，
// 由下一次上报（间隔已过）或读取/清空前的 flush 刷盘。
func (st *auditRecordStore) maybeSaveLocked() {
	if !st.dirty {
		return
	}
	if !st.lastSave.IsZero() && time.Since(st.lastSave) < auditRecordSaveMinInterval {
		return
	}
	st.saveLocked()
}

// flush 脏数据立即落盘（读取/清空前调用，保证文件与内存一致）。
func (st *auditRecordStore) flush() {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.dirty {
		st.saveLocked()
	}
}

// appendBatch 批量追加一批记录（一次上报一调用）：分配自增
// ID、滚动淘汰、节流落盘。返回实际追加条数。
func (st *auditRecordStore) appendBatch(recs []AuditRecord) int {
	if len(recs) == 0 {
		return 0
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	for i := range recs {
		recs[i].ID = st.nextID
		st.nextID++
		st.records = append(st.records, recs[i])
	}
	st.trimLocked()
	st.dirty = true
	st.maybeSaveLocked()
	return len(recs)
}

// clear 清空全部记录并立即落盘（NextID 不重置，ID 不复用）。
// 返回清掉的条数。
func (st *auditRecordStore) clear() int {
	st.mu.Lock()
	defer st.mu.Unlock()
	n := len(st.records)
	st.records = []AuditRecord{}
	st.dirty = true
	st.saveLocked()
	return n
}

// snapshot 全部记录副本（旧→新）。
func (st *auditRecordStore) snapshot() []AuditRecord {
	st.mu.Lock()
	defer st.mu.Unlock()
	out := make([]AuditRecord, len(st.records))
	copy(out, st.records)
	return out
}

// ---------- 上报接入 ----------

// truncateRunes 按字截断（不截半个汉字）。
func truncateRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max])
}

// sanitizeAuditText 清洗上报文本：去首尾空白与控制字符后截断。
func sanitizeAuditText(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	var b strings.Builder
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	return truncateRunes(strings.TrimSpace(b.String()), maxRunes)
}

// clampAuditHitTime 时间合理性钳制：<=0 用收到时刻；早于
// 30 天前钳到 30 天前；晚于收到时刻 5 分钟（时钟漂移容忍）
// 钳到收到时刻。防异常上报把记录时间写到远古/未来。
func clampAuditHitTime(ts int64, now time.Time) int64 {
	nowUnix := now.Unix()
	if ts <= 0 {
		return nowUnix
	}
	if ts < nowUnix-30*24*3600 {
		return nowUnix - 30*24*3600
	}
	if ts > nowUnix+300 {
		return nowUnix
	}
	return ts
}

// auditHitUserName 按 user_key 查显示名（归属解析的第二步）：
// 订阅用户取 Name（空时取登录账号），独立合并订阅取 Name，
// 集中用户取集中用户表里的 Name。查不到返回空串（调用方记
// 未归属，绝不猜人）。
func (s *Server) auditHitUserName(userKey string) string {
	kind, id, found := strings.Cut(userKey, ":")
	if !found {
		return ""
	}
	switch kind {
	case "subuser":
		if u := findSubUserByID(s.cfg.SubUsers, id); u != nil {
			if strings.TrimSpace(u.Name) != "" {
				return u.Name
			}
			return u.Username
		}
	case "indmerged":
		if ims := findIndependentMergedSubByID(s.cfg.IndependentMergedSubs, id); ims != nil {
			return ims.Name
		}
	}
	for _, rows := range s.cfg.CentralUsers {
		for _, u := range rows {
			if u.UserID == userKey {
				return u.Name
			}
		}
	}
	return ""
}

// ingestNodeAuditHits 处理上报里的 audit_hits 字段。畸形整段
// 丢弃（返回 0），绝不影响流量记账；单条不合法（域名为空、
// count<1）跳过该条。归属解析失败记未归属（不跳过、不记错
// 人）——命中本身仍是审计事实。
func (s *Server) ingestNodeAuditHits(raw json.RawMessage, node *BackendNode, now time.Time) int {
	if len(raw) == 0 || s.auditRecords == nil || node == nil {
		return 0
	}
	var hits []nodeTrafficAuditHit
	if err := json.Unmarshal(raw, &hits); err != nil {
		return 0
	}
	if len(hits) > auditHitMaxPerReport {
		hits = hits[:auditHitMaxPerReport]
	}
	recs := make([]AuditRecord, 0, len(hits))
	for _, h := range hits {
		domain := sanitizeAuditText(strings.ToLower(h.Domain), 253)
		if domain == "" || h.Count < 1 {
			continue
		}
		count := h.Count
		if count > auditHitMaxCount {
			count = auditHitMaxCount
		}
		first := clampAuditHitTime(h.FirstSeenAt, now)
		last := clampAuditHitTime(h.LastSeenAt, now)
		if first > last {
			first = last
		}
		rec := AuditRecord{
			NodeID:      node.ID,
			NodeName:    truncateRunes(strings.TrimSpace(node.Name), 64),
			RuleName:    sanitizeAuditText(h.RuleName, maxAuditRuleName),
			Domain:      domain,
			Count:       count,
			FirstSeenAt: first,
			LastSeenAt:  last,
			ReceivedAt:  now.Unix(),
		}
		// 归属：与 connections 同口径解析；解析成功且查到名字
		// 才记人，否则未归属（UserID/UserName 留空）。
		if key, why := s.parseBackendTrafficUserKey(h.UserKey); why == "" {
			if name := s.auditHitUserName(key); strings.TrimSpace(name) != "" {
				rec.UserID = key
				rec.UserName = truncateRunes(strings.TrimSpace(name), 64)
			}
		}
		recs = append(recs, rec)
	}
	return s.auditRecords.appendBatch(recs)
}

// ---------- 查询 / 清空 API（会话认证） ----------

// auditRecordResp 一条记录的回包形状：unattributed 标未归属，
// 前端据此显示「未归属」（user_name 本身留空，不伪造名字）。
func auditRecordResp(r AuditRecord) map[string]any {
	return map[string]any{
		"id": r.ID, "node_id": r.NodeID, "node_name": r.NodeName,
		"user_id": r.UserID, "user_name": r.UserName,
		"unattributed":  r.UserID == "",
		"rule_name":     r.RuleName,
		"domain":        r.Domain,
		"count":         r.Count,
		"first_seen_at": r.FirstSeenAt,
		"last_seen_at":  r.LastSeenAt,
		"received_at":   r.ReceivedAt,
	}
}

// handleAuditRecordsList GET /api/v1/audit-records：分页 +
// 搜索（用户/节点/规则/域名，含「未归属」）+ 排序
// （sort=time_desc|time_asc|count_desc|count_asc，默认
// time_desc；时间按 last_seen_at，次数相同/时间相同按 ID
// 倒序保证稳定）。page_size 只认 10/20/50/100，其余按 20。
func (s *Server) handleAuditRecordsList(w http.ResponseWriter, r *http.Request) {
	if s.auditRecords != nil {
		s.auditRecords.flush()
	}
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	if len(q) > 200 {
		q = q[:200]
	}
	sortMode := r.URL.Query().Get("sort")
	switch sortMode {
	case "time_desc", "time_asc", "count_desc", "count_asc":
	default:
		sortMode = "time_desc"
	}
	page := 1
	if n, err := strconv.Atoi(r.URL.Query().Get("page")); err == nil && n >= 1 {
		page = n
	}
	pageSize := 20
	if n, err := strconv.Atoi(r.URL.Query().Get("page_size")); err == nil {
		switch n {
		case 10, 20, 50, 100:
			pageSize = n
		}
	}
	var all []AuditRecord
	if s.auditRecords != nil {
		all = s.auditRecords.snapshot()
	}
	filtered := make([]AuditRecord, 0, len(all))
	for _, rec := range all {
		if q != "" {
			userLabel := rec.UserName
			if rec.UserID == "" {
				userLabel = "未归属"
			}
			hay := strings.ToLower(strings.Join([]string{
				userLabel, rec.UserID, rec.NodeName, rec.RuleName, rec.Domain,
			}, " "))
			if !strings.Contains(hay, q) {
				continue
			}
		}
		filtered = append(filtered, rec)
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		a, b := filtered[i], filtered[j]
		switch sortMode {
		case "time_asc":
			if a.LastSeenAt != b.LastSeenAt {
				return a.LastSeenAt < b.LastSeenAt
			}
			return a.ID < b.ID
		case "count_desc":
			if a.Count != b.Count {
				return a.Count > b.Count
			}
		case "count_asc":
			if a.Count != b.Count {
				return a.Count < b.Count
			}
			return a.ID < b.ID
		default: // time_desc
			if a.LastSeenAt != b.LastSeenAt {
				return a.LastSeenAt > b.LastSeenAt
			}
		}
		return a.ID > b.ID
	})
	total := len(filtered)
	totalPages := 0
	if total > 0 {
		totalPages = (total + pageSize - 1) / pageSize
	}
	if totalPages > 0 && page > totalPages {
		page = totalPages
	}
	start := (page - 1) * pageSize
	if start > total {
		start = total
	}
	end := start + pageSize
	if end > total {
		end = total
	}
	records := make([]map[string]any, 0, end-start)
	for _, rec := range filtered[start:end] {
		records = append(records, auditRecordResp(rec))
	}
	writeJSON(w, 200, okResp(map[string]any{
		"records": records, "total": total, "retained_total": len(all),
		"page": page, "page_size": pageSize, "total_pages": totalPages,
		"q": r.URL.Query().Get("q"), "sort": sortMode,
		"max_records": auditRecordMaxRecords,
	}))
}

// handleAuditRecordsClear DELETE /api/v1/audit-records（及
// POST /api/v1/audit-records/clear）：清空全部审计记录。
// 前端二次确认；清空记操作审计，记录 ID 不复用。
func (s *Server) handleAuditRecordsClear(w http.ResponseWriter, r *http.Request) {
	cleared := 0
	if s.auditRecords != nil {
		cleared = s.auditRecords.clear()
	}
	s.audit(s.currentUser(r), "清空审计记录", "", "成功", "清空 "+strconv.Itoa(cleared)+" 条")
	writeJSON(w, 200, okResp(map[string]any{"cleared": cleared}))
}
