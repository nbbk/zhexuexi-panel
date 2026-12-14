package main

// ---------- 第三方连接统计（v1.4.108） ----------
//
// 第三方客户端不报心跳，连接来源只能从节点侧看：agent 随
// 现有约 60 秒流量上报带 connections 字段（每用户当前连接的
// 来源 IP 清单，agent 内部去重聚合），面板按用户存连接来源
// 记录，在线统计页「第三方连接」区展示。与自家客户端心跳
// 设备区口径不同，分开统计、不混算。
//
// 硬口径：
//   - 纯新增：老 agent 不带 connections 一切照常；新字段用
//     json.RawMessage 单独解码，畸形时整段丢弃，流量记账
//     与健康上报不受影响（decodeJSON 全局严格解码不放宽）。
//   - 连接来源不是设备数：同 WiFi 多台共用一个 IP、切网络
//     一台多个 IP，只作参考（界面感叹号写明）。
//   - B 链接来源是中转机 IP：来源属于已登记中转机时标
//     via_relay，展示「经中转」不查城市，免得误判异地。
//   - IP 定位复用 v1.4.106 离线库与降级口径；IPv6 来源
//     显示未知。只在面板展示。

import (
	"encoding/json"
	"net"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// connRecordTTL 连接来源记录保留期：超过未见自动删。
	connRecordTTL = 30 * 24 * time.Hour
	// connMaxPerUser 每用户连接来源上限，超了删最久未见的。
	connMaxPerUser = 50
)

// nodeTrafficConnEntry agent 上报的一条连接来源。user_key
// 口径与流量上报一致（subuser:su-… / indmerged:ms-…）。
type nodeTrafficConnEntry struct {
	UserKey    string `json:"user_key"`
	SourceIP   string `json:"source_ip"`
	Protocol   string `json:"protocol,omitempty"`
	InboundTag string `json:"inbound_tag,omitempty"`
}

// userConnRec 一条连接来源记录（按用户存）。
type userConnRec struct {
	IP         string `json:"ip"`
	Protocol   string `json:"protocol,omitempty"`
	InboundTag string `json:"inbound_tag,omitempty"`
	NodeID     int64  `json:"node_id"`
	NodeName   string `json:"node_name,omitempty"`
	City       string `json:"city,omitempty"`
	ISP        string `json:"isp,omitempty"`
	ViaRelay   bool   `json:"via_relay,omitempty"`
	// Source 记录来源（v1.4.109）："" / "node" = 节点 agent
	// 上报（旧记录为空按 node）；"relay" = 中转机入口采集
	// （真实来源 IP，ViaRelay=true 且照常查城市）。
	Source string `json:"source,omitempty"`
	// RelayPort 中转监听端口（Source=relay 才有）。
	RelayPort int `json:"relay_port,omitempty"`
	// RemoteAddr/RemotePort 中转路由目标（Source=relay 才有，
	// 未归属记录保留目标信息便于排查）。
	RemoteAddr string `json:"remote_addr,omitempty"`
	RemotePort int    `json:"remote_port,omitempty"`
	FirstSeen  int64  `json:"first_seen"`
	LastSeen   int64  `json:"last_seen"`
}

// userConnStore 按 user_key 存连接来源清单，落
// PANEL_HOME/user_connections.json，重启不丢，备份随数据
// 目录走。文件损坏降级为空表。
type userConnStore struct {
	mu   sync.Mutex
	path string
	data map[string][]*userConnRec
}

func newUserConnStore(path string) *userConnStore {
	st := &userConnStore{path: path, data: map[string][]*userConnRec{}}
	if b, err := os.ReadFile(path); err == nil {
		var m map[string][]*userConnRec
		if json.Unmarshal(b, &m) == nil && m != nil {
			st.data = m
		}
	}
	return st
}

func (st *userConnStore) saveLocked() {
	b, err := json.MarshalIndent(st.data, "", "  ")
	if err != nil {
		return
	}
	_ = writeFileAtomic(st.path, b, 0o600)
}

func (st *userConnStore) purgeExpiredLocked(now time.Time) bool {
	cutoff := now.Add(-connRecordTTL).Unix()
	changed := false
	for key, recs := range st.data {
		kept := recs[:0]
		for _, r := range recs {
			if r != nil && r.LastSeen >= cutoff {
				kept = append(kept, r)
			} else {
				changed = true
			}
		}
		if len(kept) == 0 {
			delete(st.data, key)
		} else {
			st.data[key] = kept
		}
	}
	return changed
}

// recordBatch 批量登记一批连接来源（一次上报一调用，统一
// 落盘一次）。同（用户，IP，协议，节点，来源，中转端口，
// 路由目标）视为同一条，刷新 LastSeen 与城市缓存——来源与
// 中转端口进键，免得中转采集的真实来源与节点直连同 IP
// 混成一条。条目可自带 lastSeen（中转采集时刻，0 = 用
// now，节点上报路径行为不变）；LastSeen 只进不退。返回
// 登记条数。
func (st *userConnStore) recordBatch(entries []connIngestEntry, now time.Time) int {
	if len(entries) == 0 {
		return 0
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	st.purgeExpiredLocked(now)
	n := 0
	for _, e := range entries {
		seen := e.lastSeen
		if seen <= 0 {
			seen = now.Unix()
		}
		recs := st.data[e.userKey]
		found := false
		for _, r := range recs {
			if r.IP == e.rec.IP && r.Protocol == e.rec.Protocol && r.NodeID == e.rec.NodeID &&
				r.Source == e.rec.Source && r.RelayPort == e.rec.RelayPort &&
				r.RemoteAddr == e.rec.RemoteAddr && r.RemotePort == e.rec.RemotePort {
				if seen > r.LastSeen {
					r.LastSeen = seen
				}
				if r.FirstSeen <= 0 || seen < r.FirstSeen {
					r.FirstSeen = seen
				}
				r.InboundTag = e.rec.InboundTag
				r.NodeName = e.rec.NodeName
				r.City, r.ISP, r.ViaRelay = e.rec.City, e.rec.ISP, e.rec.ViaRelay
				found = true
				break
			}
		}
		if !found {
			e.rec.FirstSeen = seen
			e.rec.LastSeen = seen
			recs = append(recs, e.rec)
			if len(recs) > connMaxPerUser {
				sort.Slice(recs, func(i, j int) bool { return recs[i].LastSeen < recs[j].LastSeen })
				recs = recs[len(recs)-connMaxPerUser:]
			}
			st.data[e.userKey] = recs
		}
		n++
	}
	st.saveLocked()
	return n
}

type connIngestEntry struct {
	userKey string
	rec     *userConnRec
	// lastSeen 条目自带的最近见时刻（中转采集时刻）；0 = 入账时刻。
	lastSeen int64
}

// connsOf 返回某 user_key 的连接来源副本（最近见的在前），
// 顺带清过期。无记录返回空切片。
func (st *userConnStore) connsOf(userKey string, now time.Time) []userConnRec {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.purgeExpiredLocked(now) {
		st.saveLocked()
	}
	out := []userConnRec{}
	for _, r := range st.data[userKey] {
		if r != nil {
			out = append(out, *r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LastSeen > out[j].LastSeen })
	return out
}

// mergedConnsOf 合并展示口径（v1.4.109）：用户有近期
// （5 分钟内）中转采集记录（Source=relay，真实来源）时，
// 隐藏其节点侧经中转记录（Source 空/node 且 ViaRelay，
// 来源只是中转机 IP），避免同一条 B 连接重复计数；没有
// 近期采集记录时保留节点侧记录，退回显示「经中转」。
// 存储不删，只是展示合并。
func (st *userConnStore) mergedConnsOf(userKey string, now time.Time) []userConnRec {
	return mergeConnDisplay(st.connsOf(userKey, now), now)
}

func mergeConnDisplay(recs []userConnRec, now time.Time) []userConnRec {
	hasRecentRelay := false
	for _, r := range recs {
		if r.Source == "relay" && now.Unix()-r.LastSeen <= int64(userOnlineWindow/time.Second) {
			hasRecentRelay = true
			break
		}
	}
	if !hasRecentRelay {
		return recs
	}
	out := make([]userConnRec, 0, len(recs))
	for _, r := range recs {
		if r.Source != "relay" && r.ViaRelay {
			continue
		}
		out = append(out, r)
	}
	return out
}

// snapshotAll 全部用户连接记录的副本（中转入账候选判定用）。
func (st *userConnStore) snapshotAll() map[string][]userConnRec {
	st.mu.Lock()
	defer st.mu.Unlock()
	out := make(map[string][]userConnRec, len(st.data))
	for key, recs := range st.data {
		cp := make([]userConnRec, 0, len(recs))
		for _, r := range recs {
			if r != nil {
				cp = append(cp, *r)
			}
		}
		out[key] = cp
	}
	return out
}

// recomputeLocations 逐条重算连接记录的位置字段（存量自愈，
// 见 healStoredLocations）：fn 返回 true 表示该条有改动。
// 有改动才落盘，返回改了几条。
func (st *userConnStore) recomputeLocations(fn func(r *userConnRec) bool) int {
	st.mu.Lock()
	defer st.mu.Unlock()
	changed := 0
	for _, recs := range st.data {
		for _, r := range recs {
			if r != nil && fn(r) {
				changed++
			}
		}
	}
	if changed > 0 {
		st.saveLocked()
	}
	return changed
}

// onlineConnCount 全部用户当前在线连接来源数（5 分钟窗口，
// 与在线用户同口径；按合并展示口径数——有中转采集记录时
// 节点侧经中转记录不重复计；未归属伪键不算用户来源）。
func (st *userConnStore) onlineConnCount(now time.Time) int {
	st.mu.Lock()
	snapshot := make(map[string][]userConnRec, len(st.data))
	for key, recs := range st.data {
		cp := make([]userConnRec, 0, len(recs))
		for _, r := range recs {
			if r != nil {
				cp = append(cp, *r)
			}
		}
		snapshot[key] = cp
	}
	st.mu.Unlock()
	n := 0
	for key, recs := range snapshot {
		if key == relayUnattributedKey {
			continue
		}
		for _, r := range mergeConnDisplay(recs, now) {
			if now.Unix()-r.LastSeen <= int64(userOnlineWindow/time.Second) {
				n++
			}
		}
	}
	return n
}

// relayIPSet 已登记中转机的 IP 集合：本机 RelayAddr（本机
// 是中转时）＋各远程面板快照的 RelayAddr 与 machine_ip
// （v1.4.109：远程面板随 central/status 下发本机公网 IP，
// 域名登记的中转机靠它命中——此前只认 IP 字面量，域名
// 登记时中转来源被当普通来源查城市）＋远程面板地址里的
// IP 字面量。不在上报路径上做 DNS 解析；老远程面板不下发
// machine_ip 时该台仍靠 RelayAddr/IP 字面量识别。
func (s *Server) relayIPSet() map[string]bool {
	set := map[string]bool{}
	add := func(v string) {
		v = strings.TrimSpace(v)
		if ip := net.ParseIP(v); ip != nil {
			set[ip.String()] = true
		}
	}
	if rc, _, err := s.readRelayConf(); err == nil && rc != nil {
		add(rc.RelayAddr)
	}
	for _, rem := range s.cfg.Remotes {
		if u, err := url.Parse(rem.BaseURL); err == nil {
			add(u.Hostname())
		}
	}
	s.centralMu.Lock()
	for _, snap := range s.centralCache {
		if snap != nil {
			add(snap.RelayAddr)
			add(snap.MachineIP)
		}
	}
	s.centralMu.Unlock()
	return set
}

// sanitizeConnProtocol 协议名只留小写字母数字与 -（如
// vless/hysteria2/anytls），截断 32；清洗后为空归空串。
func sanitizeConnProtocol(p string) string {
	p = strings.ToLower(strings.TrimSpace(p))
	var b strings.Builder
	for _, c := range p {
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' {
			b.WriteRune(c)
		}
		if b.Len() >= 32 {
			break
		}
	}
	return b.String()
}

// ingestNodeConnections 处理上报里的 connections 字段。
// 畸形整段丢弃（返回 0），绝不影响流量记账；单条不合法
// （user_key 解析失败、IP 不合法）跳过该条。
func (s *Server) ingestNodeConnections(raw json.RawMessage, node *BackendNode, now time.Time) int {
	if len(raw) == 0 || s.conns == nil || node == nil {
		return 0
	}
	var entries []nodeTrafficConnEntry
	if err := json.Unmarshal(raw, &entries); err != nil {
		return 0
	}
	if len(entries) > nodeTrafficMaxEntries {
		entries = entries[:nodeTrafficMaxEntries]
	}
	relayIPs := s.relayIPSet()
	batch := make([]connIngestEntry, 0, len(entries))
	for _, e := range entries {
		key, why := s.parseBackendTrafficUserKey(e.UserKey)
		if why != "" {
			continue
		}
		ip := net.ParseIP(strings.TrimSpace(e.SourceIP))
		if ip == nil {
			continue
		}
		ipStr := ip.String()
		rec := &userConnRec{
			IP:         ipStr,
			Protocol:   sanitizeConnProtocol(e.Protocol),
			InboundTag: strings.TrimSpace(e.InboundTag),
			NodeID:     node.ID,
			NodeName:   node.Name,
		}
		if len(rec.InboundTag) > 64 {
			rec.InboundTag = rec.InboundTag[:64]
		}
		if relayIPs[ipStr] {
			rec.ViaRelay = true
		} else {
			rec.City, rec.ISP = s.ipLocation(ipStr)
		}
		batch = append(batch, connIngestEntry{userKey: key, rec: rec})
	}
	return s.conns.recordBatch(batch, now)
}
