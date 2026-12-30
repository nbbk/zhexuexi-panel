package main

import (
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// ---------- 审计规则（v1.4.112） ----------
// 全局域名审计规则：面板统一维护，随节点配置文档下发到全部后端
// 节点（audit_rules 字段，只下发启用规则），由 agent 在落地节点上
// 对目标域名做匹配拦截。直连（A）、中转（B）、上游（C）三条链路
// 最终都在落地节点出站，拦截在同一处生效。纯 IP 访问、客户端不
// 带域名时没有域名可匹配，规则不生效。规则执行需要 agent 0.1.21
// 及以上；旧 agent 忽略配置文档里的未知字段，规则不生效但其余
// 功能照常。规则变更后 bump 全部节点 ConfigVersion，配置文档
// ETag 含内容哈希，agent 下次拉取（约 60 秒内）即拿到新规则。
//
// 存储：config.json 的 audit_rules 字段（与 announcements 同款
// 口径，备份/恢复跟走）。首次启动（audit_rules_seeded 未置位且
// 规则为空）写入七条预置规则（默认禁用，一键启用）；种子标记
// 落盘后，预置规则被删除也不会在重启时自动恢复。

const (
	auditRuleKindDomain = "domain" // 域名后缀：pattern 本身及其全部子域名
	auditRuleKindRegexp = "regexp" // 正则：对目标域名做正则匹配

	maxAuditRules       = 200
	maxAuditRuleName    = 64
	maxAuditRuleDesc    = 200
	maxAuditRulePattern = 512

	// auditRuleAgentMinVersion 审计规则生效所需的最低 agent 版本。
	auditRuleAgentMinVersion = "0.1.21"

	// presetRhinoPatternV1 Rhino 预置旧正则（v1.4.112–1.4.115）：
	// 连官网、更新推送与 Enscape 接口一起拦。仅供迁移比对：
	// 现网规则 pattern 与它逐字相同（用户没改过）才自动改窄。
	presetRhinoPatternV1 = `(.*\.|)(api\.mcneel|rhino3d|api2\.enscape3d|feed\.rhino3d|accounts\.rhino3d)\.(cn|com|work|net|xyz|app|org)`
	// presetRhinoPattern Rhino 预置现正则（v1.4.116 起）：只拦
	// 授权验证与账号域名，官网、更新推送与 Enscape 接口放行。
	presetRhinoPattern = `(.*\.|)(api\.mcneel|accounts\.rhino3d)\.(cn|com|work|net|xyz|app|org)`
	// presetRhinoDescription Rhino 预置现说明（与 pattern 同步）。
	presetRhinoDescription = "拦截 Rhino 授权验证与账号域名（api.mcneel、accounts.rhino3d）；官网、更新推送与 Enscape 接口不拦。"

	// presetCorelPatternV1 Corel 预置旧正则（v1.4.112–1.4.116）：
	// 连 corel 全部域名与官网一起拦。仅供迁移比对（同 Rhino 口径）。
	presetCorelPatternV1 = `(.*\.|)(origin-mc\.corel|corel|mc\.corel|apps\.corel|www\.corel)\.(cn|com|app|network)`
	// presetCorelPattern Corel 预置现正则（v1.4.117 起）：只拦
	// 注册/验证四域名，官网与在线内容放行。结尾锚定防误伤。
	presetCorelPattern = `(^|\.)(apps\.corel\.com|mc\.corel\.com|origin-mc\.corel\.com|iws\.corel\.com)$`
	// presetCorelDescription Corel 预置现说明（与 pattern 同步）。
	presetCorelDescription = "拦截 Corel 注册与授权验证域名（apps.corel.com、mc.corel.com、origin-mc.corel.com、iws.corel.com）；官网与在线内容不拦。"

	// presetAdobePatternV1 Adobe 预置旧正则（v1.4.117）：只拦
	// genuine.adobe.com、adobegenuine.com 与 gc.adobe.com。
	// 仅供迁移比对：现网规则 pattern 与它逐字相同（用户没改
	// 过）才自动扩充（同 Rhino/Corel 口径）。
	presetAdobePatternV1 = `(^|\.)(genuine\.adobe\.com|adobegenuine\.com|gc\.adobe\.com)$`
	// presetAdobePattern Adobe 预置现正则（v1.4.118 起扩充）：
	// 拦正版校验域名（genuine.adobe.com、adobegenuine.com、
	// gc.adobe.com、ic.adobe.io、cc-api-data.adobe.io、
	// agsupdate.adobe.com，含各自子域名）、官方 Genuine 端点
	// gocart-web-prod-* 前缀的 elb.amazonaws.com 主机（只拦该
	// 前缀，不整封 elb.amazonaws.com）、恰好 10 位小写字母
	// 数字的随机验证域名（<10 位>.adobe.io）与 adobestats.io
	// 及其全部子域名。登录、授权服务与云端 AI 接口不拦。两端
	// 锚定防误伤同名后缀与仿冒域名（如 fakeic.adobe.io、
	// ic.adobe.io.evil.com 不命中）。
	presetAdobePattern = `(^|\.)(genuine\.adobe\.com|adobegenuine\.com|gc\.adobe\.com|ic\.adobe\.io|cc-api-data\.adobe\.io|agsupdate\.adobe\.com|adobestats\.io)$|^gocart-web-prod-[a-z0-9-]+(\.[a-z0-9-]+)*\.elb\.amazonaws\.com$|^[a-z0-9]{10}\.adobe\.io$`
	// presetAdobeDescription Adobe 预置现说明（与 pattern 同步）。
	presetAdobeDescription = "拦截 Adobe 正版校验与随机验证域名（genuine.adobe.com、adobegenuine.com、gc.adobe.com、ic.adobe.io、cc-api-data.adobe.io、agsupdate.adobe.com、adobestats.io、随机 10 位 .adobe.io 等）；登录、授权与云端 AI 不拦。"
)

// AuditRule 一条审计规则（面板侧存储形状）。
type AuditRule struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Kind        string `json:"kind"`
	Pattern     string `json:"pattern"`
	Enabled     bool   `json:"enabled"`
	Preset      bool   `json:"preset,omitempty"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

// nodeAuditRuleDoc 下发给 agent 的一条审计规则（与 agent 侧约定
// 形状：只含 name/kind/pattern，描述与启停状态不下发）。
type nodeAuditRuleDoc struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Pattern string `json:"pattern"`
}

// presetAuditRules 七条预置规则（默认禁用）：软件联网检测、
// 高精度定位与常见安全/下载类服务的域名拦截，管理员按需一键
// 启用。前四条为软件联网检测，后三条为常见类别自写规则。ID
// 固定，种子写入后与普通规则一样可编辑、启停、删除。BT 协议
// 特征、SPAM 端口类流量不带域名，本引擎（域名匹配）做不了，
// 不设预置，教程与说明弹窗里写明该盲区。
func presetAuditRules(now string) []AuditRule {
	return []AuditRule{
		{
			ID: "preset-corel", Name: "Corel 软件联网检测域名拦截", Kind: auditRuleKindRegexp,
			Description: presetCorelDescription,
			Pattern:     presetCorelPattern,
			Preset:      true, CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "preset-adobe", Name: "Adobe 软件联网检测域名拦截", Kind: auditRuleKindRegexp,
			Description: presetAdobeDescription,
			Pattern:     presetAdobePattern,
			Preset:      true, CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "preset-rhino", Name: "Rhino 软件联网检测域名拦截", Kind: auditRuleKindRegexp,
			Description: presetRhinoDescription,
			Pattern:     presetRhinoPattern,
			Preset:      true, CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "preset-baidu-location", Name: "百度高精度定位域名拦截", Kind: auditRuleKindRegexp,
			Description: "拦截百度高精度定位相关域名（api/ps/sv/offnavi/newvector/ulog.imap/newloc 等子域）。",
			Pattern:     `(api|ps|sv|offnavi|newvector|ulog\.imap|newloc|\.map)\.(baidu|n\.shifen)\.com`,
			Preset:      true, CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "preset-360", Name: "360 服务域名拦截", Kind: auditRuleKindRegexp,
			Description: "拦截 360 与 so.com 相关服务域名（含全部子域名）。",
			Pattern:     `(^|\.)(360\.cn|360\.com|so\.com)$`,
			Preset:      true, CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "preset-xunlei", Name: "迅雷服务域名拦截", Kind: auditRuleKindRegexp,
			Description: "拦截迅雷相关服务域名（xunlei.com、sandai.net，含全部子域名）。",
			Pattern:     `(^|\.)(xunlei\.com|sandai\.net)$`,
			Preset:      true, CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "preset-qq-guanjia", Name: "QQ 管家域名拦截", Kind: auditRuleKindRegexp,
			Description: "拦截 QQ 管家相关服务域名（guanjia.qq.com、pc.qq.com，含全部子域名）。",
			Pattern:     `(^|\.)(guanjia\.qq\.com|pc\.qq\.com)$`,
			Preset:      true, CreatedAt: now, UpdatedAt: now,
		},
	}
}

// seedAuditRules 首次启动写入预置规则：只在从未种子过且规则表
// 为空时写（老面板升级、备份恢复出空表但种子标记已置位时不写；
// 已有规则但没标记时只补标记，不注入预置）。返回是否改动了
// config（调用方负责落盘）。
func (s *Server) seedAuditRules() bool {
	if s.cfg.AuditRulesSeeded {
		return false
	}
	s.cfg.AuditRulesSeeded = true
	if len(s.cfg.AuditRules) == 0 {
		now := time.Now().UTC().Format(time.RFC3339)
		s.cfg.AuditRules = presetAuditRules(now)
		// 种子已含 Adobe 预置，补入标记一并置位（见
		// ensureAdobePresetAuditRule）。
		s.cfg.AuditAdobePresetSeeded = true
	}
	return true
}

// ensureAdobePresetAuditRule Adobe 预置补入（v1.4.117 新增预置）：
// 预置只在首次种子时写入，已升级面板的规则表里没有 preset-adobe。
// 启动加载时若补入标记未置位：无此规则则补入（默认禁用），已有
// 则只置标记不改规则；标记置位后用户删掉它也不会再补入。幂等。
// 返回是否改动了 config（调用方落盘，与 seedAuditRules 同一路径）。
func (s *Server) ensureAdobePresetAuditRule() bool {
	if s.cfg.AuditAdobePresetSeeded {
		return false
	}
	s.cfg.AuditAdobePresetSeeded = true
	if s.findAuditRule("preset-adobe") != nil {
		return true
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for _, r := range presetAuditRules(now) {
		if r.ID == "preset-adobe" {
			s.cfg.AuditRules = append(s.cfg.AuditRules, r)
			break
		}
	}
	return true
}

// migratePresetAuditRule 预置 pattern 迁移（Rhino v1.4.116、
// Corel v1.4.117 改窄，Adobe v1.4.118 扩充，同口径）：预置只
// 在首次种子时写入，已升级面板的规则
// 表里仍是旧正则，只改预置定义对现网无效。启动加载时若该预置
// 的 pattern 与旧预置逐字相同（用户没改过），把 pattern 与
// description 更新为新版，Enabled、CreatedAt 等其余字段原样
// 保留；用户改过 pattern 的一律不动。幂等：已是新版或规则不
// 存在时无变化。返回是否改动了 config（调用方落盘，与
// seedAuditRules 同一路径）。
func (s *Server) migratePresetAuditRule(id, oldPattern, newPattern, newDescription string) bool {
	r := s.findAuditRule(id)
	if r == nil || r.Pattern != oldPattern {
		return false
	}
	r.Pattern = newPattern
	r.Description = newDescription
	return true
}

// migrateRhinoPresetAuditRule Rhino 预置改窄迁移（v1.4.116）。
func (s *Server) migrateRhinoPresetAuditRule() bool {
	return s.migratePresetAuditRule("preset-rhino", presetRhinoPatternV1, presetRhinoPattern, presetRhinoDescription)
}

// migrateCorelPresetAuditRule Corel 预置改窄迁移（v1.4.117）。
func (s *Server) migrateCorelPresetAuditRule() bool {
	return s.migratePresetAuditRule("preset-corel", presetCorelPatternV1, presetCorelPattern, presetCorelDescription)
}

// migrateAdobePresetAuditRule Adobe 预置扩充迁移（v1.4.118）。
func (s *Server) migrateAdobePresetAuditRule() bool {
	return s.migratePresetAuditRule("preset-adobe", presetAdobePatternV1, presetAdobePattern, presetAdobeDescription)
}

// enabledAuditRuleDocs 下发用的启用规则列表（存储顺序；无启用
// 规则时返回 nil，配置文档里 audit_rules 字段省略）。
func (s *Server) enabledAuditRuleDocs() []nodeAuditRuleDoc {
	var out []nodeAuditRuleDoc
	for _, r := range s.cfg.AuditRules {
		if !r.Enabled {
			continue
		}
		out = append(out, nodeAuditRuleDoc{Name: r.Name, Kind: r.Kind, Pattern: r.Pattern})
	}
	return out
}

// findAuditRule 按 ID 找规则：找不到返回 nil。
func (s *Server) findAuditRule(id string) *AuditRule {
	for i := range s.cfg.AuditRules {
		if s.cfg.AuditRules[i].ID == id {
			return &s.cfg.AuditRules[i]
		}
	}
	return nil
}

// validAuditDomain 校验域名后缀 pattern 并返回规范化结果（小写、
// 去首尾点、去 *. 前缀）。返回错误文案，空串 = 通过。
func validAuditDomain(pattern string) (string, string) {
	p := strings.ToLower(strings.TrimSpace(pattern))
	p = strings.TrimPrefix(p, "*.")
	p = strings.Trim(p, ".")
	if p == "" {
		return "", "请填要拦截的域名，例如 example.com"
	}
	if len(p) > 253 {
		return "", "域名太长，最多 253 个字符"
	}
	labels := strings.Split(p, ".")
	if len(labels) < 2 {
		return "", "域名格式不对：填完整域名，例如 example.com（该域名及其全部子域名都会被拦截）"
	}
	allNumeric := true
	for _, lb := range labels {
		if lb == "" || len(lb) > 63 {
			return "", "域名格式不对：每段 1–63 个字符，例如 example.com"
		}
		if strings.HasPrefix(lb, "-") || strings.HasSuffix(lb, "-") {
			return "", "域名格式不对：每段不能以连字符开头或结尾"
		}
		numeric := true
		for _, c := range lb {
			switch {
			case c >= 'a' && c <= 'z', c == '-':
				numeric = false
			case c >= '0' && c <= '9':
			default:
				return "", "域名格式不对：只能含字母、数字、连字符与点，不要带协议、端口或路径，例如 example.com"
			}
		}
		if !numeric {
			allNumeric = false
		}
	}
	if allNumeric {
		return "", "纯 IP 地址无法按域名匹配，请填域名，例如 example.com"
	}
	return p, ""
}

// validAuditRule 校验一条规则（新增/编辑共用）：名称必填 ≤64 字、
// 描述 ≤200 字、kind 只能是 domain/regexp、pattern 必填 ≤512 字，
// domain 做域名格式校验，regexp 须能被 Go regexp 编译且不能
// 匹配空域名。返回规范化后的字段与错误文案（空串 = 通过）。
func validAuditRule(name, desc, kind, pattern string) (string, string, string, string, string) {
	name = strings.TrimSpace(name)
	desc = strings.TrimSpace(desc)
	kind = strings.TrimSpace(kind)
	pattern = strings.TrimSpace(pattern)
	if name == "" {
		return "", "", "", "", "请填规则名称"
	}
	if utf8.RuneCountInString(name) > maxAuditRuleName {
		return "", "", "", "", "规则名称太长，最多 64 个字"
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return "", "", "", "", "规则名称不能含控制字符"
		}
	}
	if utf8.RuneCountInString(desc) > maxAuditRuleDesc {
		return "", "", "", "", "规则描述太长，最多 200 个字"
	}
	for _, r := range desc {
		if (r < 0x20 && r != '\n') || r == 0x7f {
			return "", "", "", "", "规则描述不能含控制字符"
		}
	}
	if kind != auditRuleKindDomain && kind != auditRuleKindRegexp {
		return "", "", "", "", "规则类型不对：只能选域名后缀或正则"
	}
	if pattern == "" {
		if kind == auditRuleKindDomain {
			return "", "", "", "", "请填要拦截的域名，例如 example.com"
		}
		return "", "", "", "", "请填正则表达式，例如 (.*\\.)?example\\.com"
	}
	if utf8.RuneCountInString(pattern) > maxAuditRulePattern {
		return "", "", "", "", "匹配内容太长，最多 512 个字符"
	}
	if kind == auditRuleKindDomain {
		p, msg := validAuditDomain(pattern)
		if msg != "" {
			return "", "", "", "", msg
		}
		pattern = p
	} else {
		re, err := regexp.Compile(pattern)
		if err != nil {
			return "", "", "", "", "正则表达式无法编译，请检查写法：" + err.Error()
		}
		if re.MatchString("") {
			return "", "", "", "", "正则表达式不能匹配空域名（会拦截全部域名），请写明要匹配的域名部分，例如 (.*\\.)?example\\.com"
		}
	}
	return name, desc, kind, pattern, ""
}

// saveAuditRulesAndBump 规则变更后的统一落盘：先存 config，再
// bump 全部节点 ConfigVersion 并落盘 nodes.json。agent 下次拉
// 配置（约 60 秒内）拿到新规则；配置文档 ETag 含内容哈希，
// 规则内容一变 ETag 必变。
func (s *Server) saveAuditRulesAndBump() error {
	if err := s.saveConfig(); err != nil {
		return err
	}
	s.nodes.mu.Lock()
	defer s.nodes.mu.Unlock()
	for _, node := range s.nodes.data.Nodes {
		if node != nil {
			s.nodes.bumpNodeConfigVersionLocked(node)
		}
	}
	return s.nodes.saveLocked()
}

// auditRuleResp 一条规则的回包形状（与存储形状一致）。
func auditRuleResp(r AuditRule) map[string]any {
	return map[string]any{
		"id": r.ID, "name": r.Name, "description": r.Description,
		"kind": r.Kind, "pattern": r.Pattern, "enabled": r.Enabled,
		"preset": r.Preset, "created_at": r.CreatedAt, "updated_at": r.UpdatedAt,
	}
}

// handleAuditRulesList GET /api/v1/audit-rules：规则列表（存储
// 顺序，预置在前）；空列表返回 []。
func (s *Server) handleAuditRulesList(w http.ResponseWriter, r *http.Request) {
	rules := make([]map[string]any, 0, len(s.cfg.AuditRules))
	enabled := 0
	for _, rule := range s.cfg.AuditRules {
		if rule.Enabled {
			enabled++
		}
		rules = append(rules, auditRuleResp(rule))
	}
	writeJSON(w, 200, okResp(map[string]any{
		"rules": rules, "total": len(rules), "enabled_count": enabled,
		"max_rules": maxAuditRules, "agent_min_version": auditRuleAgentMinVersion,
	}))
}

// auditRuleReq 新增/编辑规则的请求体（全量替换）：未知字段 400。
// preset 由服务端维护，请求里带了也忽略（decodeJSON 拒绝未知
// 字段，所以这里留字段但不采信）。
type auditRuleReq struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Kind        string `json:"kind"`
	Pattern     string `json:"pattern"`
	Enabled     bool   `json:"enabled"`
	Preset      bool   `json:"preset"`
}

// handleAuditRulesCreate POST /api/v1/audit-rules：新增规则。
func (s *Server) handleAuditRulesCreate(w http.ResponseWriter, r *http.Request) {
	var req auditRuleReq
	if err := decodeJSON(r, &req); err != nil {
		writeJSON(w, 400, errResp("请求格式不对"))
		return
	}
	name, desc, kind, pattern, msg := validAuditRule(req.Name, req.Description, req.Kind, req.Pattern)
	if msg != "" {
		writeJSON(w, 400, errResp(msg))
		return
	}
	if len(s.cfg.AuditRules) >= maxAuditRules {
		writeJSON(w, 400, errResp("审计规则已达上限（200 条），请先删除不用的规则"))
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	id := "ar-" + randomTokenHex(3)
	for s.findAuditRule(id) != nil {
		id = "ar-" + randomTokenHex(3)
	}
	rule := AuditRule{
		ID: id, Name: name, Description: desc, Kind: kind, Pattern: pattern,
		Enabled: req.Enabled, CreatedAt: now, UpdatedAt: now,
	}
	s.cfg.AuditRules = append(s.cfg.AuditRules, rule)
	if err := s.saveAuditRulesAndBump(); err != nil {
		writeJSON(w, 500, errResp("保存失败："+err.Error()))
		return
	}
	s.audit(s.currentUser(r), "新建审计规则", name, "成功", "")
	writeJSON(w, 200, okResp(auditRuleResp(rule)))
}

// handleAuditRulesUpdate PUT /api/v1/audit-rules/{id}：全量替换
// （预置标记保留）；不存在 404。
func (s *Server) handleAuditRulesUpdate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req auditRuleReq
	if err := decodeJSON(r, &req); err != nil {
		writeJSON(w, 400, errResp("请求格式不对"))
		return
	}
	name, desc, kind, pattern, msg := validAuditRule(req.Name, req.Description, req.Kind, req.Pattern)
	if msg != "" {
		writeJSON(w, 400, errResp(msg))
		return
	}
	rule := s.findAuditRule(id)
	if rule == nil {
		writeJSON(w, 404, errResp("没有这条审计规则"))
		return
	}
	rule.Name = name
	rule.Description = desc
	rule.Kind = kind
	rule.Pattern = pattern
	rule.Enabled = req.Enabled
	rule.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	if err := s.saveAuditRulesAndBump(); err != nil {
		writeJSON(w, 500, errResp("保存失败："+err.Error()))
		return
	}
	s.audit(s.currentUser(r), "编辑审计规则", name, "成功", "")
	writeJSON(w, 200, okResp(auditRuleResp(*rule)))
}

// handleAuditRulesEnabled PUT /api/v1/audit-rules/{id}/enabled：
// 启停一条规则（预置规则一键启用走这里）；不存在 404。
func (s *Server) handleAuditRulesEnabled(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeJSON(w, 400, errResp("请求格式不对"))
		return
	}
	rule := s.findAuditRule(id)
	if rule == nil {
		writeJSON(w, 404, errResp("没有这条审计规则"))
		return
	}
	rule.Enabled = req.Enabled
	rule.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	if err := s.saveAuditRulesAndBump(); err != nil {
		writeJSON(w, 500, errResp("保存失败："+err.Error()))
		return
	}
	action := "停用审计规则"
	if req.Enabled {
		action = "启用审计规则"
	}
	s.audit(s.currentUser(r), action, rule.Name, "成功", "")
	writeJSON(w, 200, okResp(auditRuleResp(*rule)))
}

// handleAuditRulesDelete DELETE /api/v1/audit-rules/{id}：不存在
// 404。预置规则删除后不会自动恢复（种子标记已落盘）。
func (s *Server) handleAuditRulesDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rule := s.findAuditRule(id)
	if rule == nil {
		writeJSON(w, 404, errResp("没有这条审计规则"))
		return
	}
	name := rule.Name
	for i := range s.cfg.AuditRules {
		if s.cfg.AuditRules[i].ID == id {
			s.cfg.AuditRules = append(s.cfg.AuditRules[:i], s.cfg.AuditRules[i+1:]...)
			break
		}
	}
	if err := s.saveAuditRulesAndBump(); err != nil {
		writeJSON(w, 500, errResp("保存失败："+err.Error()))
		return
	}
	s.audit(s.currentUser(r), "删除审计规则", name, "成功", "")
	writeJSON(w, 200, okResp(nil))
}
