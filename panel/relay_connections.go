package main

// ---------- 中转入口连接来源采集（v1.4.109） ----------
//
// B 链接经中转机转发，节点 agent 看到的来源是中转机 IP，
// 在线统计页只能标「经中转」查不到真实城市。本版中转机
// 本机只读采集连接表（/proc/net/nf_conntrack 为主，读不到
// 降级 ss -tun），把命中中转监听端口的真实来源 IP 随现有
// central/status 拉取链（管理面板每 2 分钟拉一次）带回管理
// 面板入账，不新增轮询/接口、不改 realm 转发配置与链路。
//
// 归属口径（映射对不上绝不记错人）：
//   - 按人转发端口（UserForward.ListenPort）命中：端口即
//     用户，直接归属该 user_key（校验不过丢弃）。
//   - 共享中转路由端口（BackendRelayRoute，全体用户共用、
//     无端口→用户映射）：先按路由目标匹配登记节点入站，
//     再看节点侧近期（5 分钟）经中转记录里恰好只有 1 个
//     候选用户时才归属；0 个或多个不猜，存未归属清单展示。
//   - 采集/下发任何失败都降级：缓存超过 5 分钟不下发，
//     管理面板退回原来的节点侧「经中转」显示，其余功能
//     不受影响。

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	// relayConnCacheTTL 采集缓存有效期：超过不随 central/status 下发。
	relayConnCacheTTL = 5 * time.Minute
	// relayConnMaxEntries 一次采集/入账上限。
	relayConnMaxEntries = 1000
	// relayConnMaxAge 入账时 last_seen 太旧丢弃（采集 60 秒 +
	// 拉取 2 分钟，正常在 3 分钟内；10 分钟外视为过期数据）。
	relayConnMaxAge = 10 * time.Minute
	// relayUnattributedKey 未归属记录的伪 user_key。
	relayUnattributedKey = "relay:unattributed"
)

// relayConnEntry 中转机采集的一条入口连接来源，随
// central/status 的 relay_connections 下发。
type relayConnEntry struct {
	UserKey    string `json:"user_key,omitempty"` // 仅按人转发端口命中时填
	ListenPort int    `json:"listen_port"`
	RemoteAddr string `json:"remote_addr,omitempty"` // 路由目标；按人转发填 LandingAddr
	RemotePort int    `json:"remote_port,omitempty"` // 按人转发为 0
	Proto      string `json:"proto"`                 // tcp / udp
	SourceIP   string `json:"source_ip"`
	LastSeen   int64  `json:"last_seen"` // 采集时刻 unix 秒
}

// relayListenTarget 一个要采集的监听端口及其归属信息。
type relayListenTarget struct {
	port       int
	userKey    string // 按人转发才有
	remoteAddr string
	remotePort int
	proto      string // tcp/udp；空 = 两种都认（按人转发）
}

// relayListenTargets 本机要采集的监听端口：启用的共享中转
// 路由 + 未停用的按人转发。都没有时返回空（采集空转跳过）。
func (s *Server) relayListenTargets() []relayListenTarget {
	var out []relayListenTarget
	if s.nodes != nil {
		s.nodes.mu.Lock()
		for _, r := range s.nodes.data.Routes {
			if !r.Enabled {
				continue
			}
			port := listenPortOf(r.ListenAddr)
			if port < 1 || port > 65535 {
				continue
			}
			proto := "tcp"
			if routeIsUDP(r) {
				proto = "udp"
			}
			out = append(out, relayListenTarget{
				port: port, remoteAddr: strings.TrimSpace(r.RemoteAddr),
				remotePort: r.RemotePort, proto: proto,
			})
		}
		s.nodes.mu.Unlock()
	}
	for _, f := range s.cfg.UserForwards {
		if f.Disabled || f.ListenPort < 1 || f.ListenPort > 65535 {
			continue
		}
		out = append(out, relayListenTarget{
			port: f.ListenPort, userKey: strings.TrimSpace(f.Key),
			remoteAddr: strings.TrimSpace(f.LandingAddr), remotePort: 0,
		})
	}
	return out
}

// 采集数据源（变量便于测试替换；生产只读）。
var (
	relayConntrackPath = "/proc/net/nf_conntrack"
	relayRunSS         = func() ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return exec.CommandContext(ctx, "ss", "-tun").Output()
	}
)

// relayConnLoop 中转入口采集后台循环（约 60 秒）：本机没有
// 启用的中转路由/按人转发时空转跳过。只读连接表，失败只
// 留旧缓存（过期自动不下发），不报错、不影响其他 loop。
func (s *Server) relayConnLoop() {
	s.collectRelayConnections(time.Now())
	t := time.NewTicker(60 * time.Second)
	defer t.Stop()
	for range t.C {
		s.collectRelayConnections(time.Now())
	}
}

// collectRelayConnections 采一轮并刷新内存缓存。无目标端口
// 直接跳过；conntrack 读不到降级 ss；都失败保留旧缓存。
func (s *Server) collectRelayConnections(now time.Time) {
	targets := s.relayListenTargets()
	if len(targets) == 0 {
		return
	}
	var entries []relayConnEntry
	if b, err := os.ReadFile(relayConntrackPath); err == nil {
		entries = parseConntrack(b, targets, now)
	} else if b, err := relayRunSS(); err == nil {
		entries = parseSSOutput(b, targets, now)
	} else {
		return // 采集失败：留旧缓存，过期后自动不下发
	}
	if len(entries) > relayConnMaxEntries {
		entries = entries[:relayConnMaxEntries]
	}
	s.relayConnMu.Lock()
	s.relayConnCache = entries
	s.relayConnAt = now
	s.relayConnMu.Unlock()
}

// relayConnectionsSnapshot 取未过期的采集缓存供下发；过期或
// 从没采到返回 ok=false（handleCentralStatus 不带该字段）。
func (s *Server) relayConnectionsSnapshot(now time.Time) ([]relayConnEntry, bool) {
	s.relayConnMu.Lock()
	defer s.relayConnMu.Unlock()
	if s.relayConnAt.IsZero() || now.Sub(s.relayConnAt) > relayConnCacheTTL {
		return nil, false
	}
	out := make([]relayConnEntry, len(s.relayConnCache))
	copy(out, s.relayConnCache)
	return out, true
}

// matchRelayTarget 按（端口，协议）找采集目标；协议为空的
// 目标（按人转发）两种协议都认。找不到返回 nil。
func matchRelayTarget(targets []relayListenTarget, port int, proto string) *relayListenTarget {
	for i := range targets {
		if targets[i].port == port && (targets[i].proto == "" || targets[i].proto == proto) {
			return &targets[i]
		}
	}
	return nil
}

// validRelaySource 来源 IP 是否可记：合法 IP、非回环/未指定/
// 链路本地、不是连接目标自身（本机/中转自身流量不记）。
func validRelaySource(src, dst string) (string, bool) {
	ip := net.ParseIP(strings.TrimSpace(src))
	if ip == nil || ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return "", false
	}
	if d := net.ParseIP(strings.TrimSpace(dst)); d != nil && d.Equal(ip) {
		return "", false
	}
	return ip.String(), true
}

func relayEntryOf(t *relayListenTarget, proto, sourceIP string, now time.Time) relayConnEntry {
	return relayConnEntry{
		UserKey: t.userKey, ListenPort: t.port,
		RemoteAddr: t.remoteAddr, RemotePort: t.remotePort,
		Proto: proto, SourceIP: sourceIP, LastSeen: now.Unix(),
	}
}

// dedupeRelayEntries 按（用户，端口，协议，来源，目标）去重聚合。
func dedupeRelayEntries(in []relayConnEntry) []relayConnEntry {
	seen := map[string]bool{}
	out := in[:0]
	for _, e := range in {
		k := e.UserKey + "|" + strconv.Itoa(e.ListenPort) + "|" + e.Proto + "|" + e.SourceIP + "|" + e.RemoteAddr + ":" + strconv.Itoa(e.RemotePort)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ListenPort != out[j].ListenPort {
			return out[i].ListenPort < out[j].ListenPort
		}
		return out[i].SourceIP < out[j].SourceIP
	})
	return out
}

// parseConntrack 解析 /proc/net/nf_conntrack：只认原始方向
// 第一组 src/dst/sport/dport，目标端口命中采集目标才记。
// TCP 只记 ESTABLISHED（TIME_WAIT 等残留不算当前来源），
// UDP 只记 [ASSURED]（未应答的可能是扫描噪声）。
func parseConntrack(data []byte, targets []relayListenTarget, now time.Time) []relayConnEntry {
	var out []relayConnEntry
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		proto := ""
		rest := f
		// 形如：ipv4 2 tcp 6 431999 ESTABLISHED src=… 或
		// ipv6 10 udp 17 29 src=… [ASSURED] …
		for i, tok := range f {
			if tok == "tcp" || tok == "udp" {
				proto = tok
				rest = f[i+1:]
				break
			}
		}
		if proto == "" {
			continue
		}
		kv := map[string]string{}
		assured := false
		established := false
		for _, tok := range rest {
			if tok == "[ASSURED]" {
				assured = true
			}
			if tok == "ESTABLISHED" {
				established = true
			}
			if k, v, ok := strings.Cut(tok, "="); ok {
				if _, dup := kv[k]; !dup { // 只取原始方向第一组
					kv[k] = v
				}
			}
		}
		if proto == "tcp" && !established {
			continue
		}
		if proto == "udp" && !assured {
			continue
		}
		dport, err := strconv.Atoi(kv["dport"])
		if err != nil {
			continue
		}
		t := matchRelayTarget(targets, dport, proto)
		if t == nil {
			continue
		}
		src, ok := validRelaySource(kv["src"], kv["dst"])
		if !ok {
			continue
		}
		out = append(out, relayEntryOf(t, proto, src, now))
	}
	return dedupeRelayEntries(out)
}

// parseSS 解析 ss -tun 输出（conntrack 不可读时降级）：
// Netid State Recv-Q Send-Q Local:Port Peer:Port …
func parseSSOutput(data []byte, targets []relayListenTarget, now time.Time) []relayConnEntry {
	var out []relayConnEntry
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) < 6 || (f[0] != "tcp" && f[0] != "udp") {
			continue
		}
		proto, state := f[0], f[1]
		if state != "ESTAB" {
			continue
		}
		_, localPortStr, err := net.SplitHostPort(f[4])
		if err != nil {
			continue
		}
		localPort, err := strconv.Atoi(localPortStr)
		if err != nil {
			continue
		}
		t := matchRelayTarget(targets, localPort, proto)
		if t == nil {
			continue
		}
		peerHost, _, err := net.SplitHostPort(f[5])
		if err != nil {
			continue
		}
		src, ok := validRelaySource(peerHost, "")
		if !ok {
			continue
		}
		out = append(out, relayEntryOf(t, proto, src, now))
	}
	return dedupeRelayEntries(out)
}

// ---------- 管理面板侧入账 ----------

// matchNodeInbound 按路由目标（地址+端口）匹配本机登记节点
// 入站：节点地址（Address 或 IPv6）与入站端口都对上才算；
// 恰好一个匹配才返回，0 个或多个返回 nil（不猜）。
func (s *Server) matchNodeInbound(remoteAddr string, remotePort int) (*BackendNode, *NodeInbound) {
	remoteAddr = strings.TrimSpace(remoteAddr)
	if remoteAddr == "" || remotePort < 1 || s.nodes == nil {
		return nil, nil
	}
	s.nodes.mu.Lock()
	defer s.nodes.mu.Unlock()
	var hitNode *BackendNode
	var hitIn *NodeInbound
	hits := 0
	for _, n := range s.nodes.data.Nodes {
		if n == nil {
			continue
		}
		if !addrEqual(n.Address, remoteAddr) && !addrEqual(n.IPv6, remoteAddr) {
			continue
		}
		for j := range n.Inbounds {
			if n.Inbounds[j].Port == remotePort {
				hits++
				hitNode, hitIn = n, &n.Inbounds[j]
			}
		}
	}
	if hits != 1 {
		return nil, nil
	}
	nodeCopy, inCopy := *hitNode, *hitIn
	return &nodeCopy, &inCopy
}

// addrEqual 地址相等判定：字符串不分大小写相等，或同为 IP
// 且数值相等（IPv6 写法差异）。
func addrEqual(a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if a == "" || b == "" {
		return false
	}
	if strings.EqualFold(a, b) {
		return true
	}
	ia, ib := net.ParseIP(a), net.ParseIP(b)
	return ia != nil && ib != nil && ia.Equal(ib)
}

// ingestRelayConnections 处理 central/status 带回的
// relay_connections 并入账。畸形整段忽略（返回 0）；单条
// 不合法（IP/端口/协议不对、last_seen 太旧、user_key 校验
// 不过）跳过该条。归属口径见文件头。
func (s *Server) ingestRelayConnections(raw json.RawMessage, now time.Time) int {
	if len(raw) == 0 || s.conns == nil {
		return 0
	}
	var entries []relayConnEntry
	if err := json.Unmarshal(raw, &entries); err != nil {
		return 0
	}
	if len(entries) > relayConnMaxEntries {
		entries = entries[:relayConnMaxEntries]
	}
	// 候选判定用入账前快照，避免本批新记的 relay 记录
	// 影响同批其他条目的候选集合。
	snapshot := s.conns.snapshotAll()
	batch := make([]connIngestEntry, 0, len(entries))
	for _, e := range entries {
		proto := strings.ToLower(strings.TrimSpace(e.Proto))
		if proto != "tcp" && proto != "udp" {
			continue
		}
		if e.ListenPort < 1 || e.ListenPort > 65535 {
			continue
		}
		ip := net.ParseIP(strings.TrimSpace(e.SourceIP))
		if ip == nil {
			continue
		}
		seen := e.LastSeen
		if seen > now.Unix() {
			seen = now.Unix() // 钳制不超当前时间（时钟偏差）
		}
		if seen <= 0 || now.Unix()-seen > int64(relayConnMaxAge/time.Second) {
			continue // 太旧丢弃
		}
		node, inbound := s.matchNodeInbound(e.RemoteAddr, e.RemotePort)
		rec := &userConnRec{
			IP:         ip.String(),
			Protocol:   proto,
			ViaRelay:   true,
			Source:     "relay",
			RelayPort:  e.ListenPort,
			RemoteAddr: strings.TrimSpace(e.RemoteAddr),
			RemotePort: e.RemotePort,
		}
		if node != nil && inbound != nil {
			rec.NodeID, rec.NodeName = node.ID, node.Name
			rec.InboundTag = inbound.InboundTag
			if p := sanitizeConnProtocol(inbound.Protocol); p != "" {
				rec.Protocol = p // 协议优先入站协议
			}
		}
		rec.City, rec.ISP = s.ipLocation(rec.IP)
		key := relayUnattributedKey
		if strings.TrimSpace(e.UserKey) != "" {
			// 按人转发端口命中：直接归属，校验不过丢弃整条。
			k, why := s.parseBackendTrafficUserKey(e.UserKey)
			if why != "" {
				continue
			}
			key = k
		} else if node != nil && inbound != nil {
			// 共享路由：节点侧近期经中转记录恰好 1 个候选才归属。
			cands := relayCandidates(snapshot, node.ID, inbound.InboundTag, now)
			if len(cands) == 1 {
				key = cands[0]
			}
		}
		batch = append(batch, connIngestEntry{userKey: key, rec: rec, lastSeen: seen})
	}
	return s.conns.recordBatch(batch, now)
}

// relayCandidates 节点侧（Source 非 relay）近期经中转记录
// 里 NodeID/InboundTag 匹配的用户集合（去重、排序）。
func relayCandidates(snapshot map[string][]userConnRec, nodeID int64, inboundTag string, now time.Time) []string {
	var out []string
	for key, recs := range snapshot {
		if key == relayUnattributedKey {
			continue
		}
		for _, r := range recs {
			if r.Source == "relay" || !r.ViaRelay {
				continue
			}
			if r.NodeID != nodeID || r.InboundTag != inboundTag {
				continue
			}
			if now.Unix()-r.LastSeen > int64(userOnlineWindow/time.Second) {
				continue
			}
			out = append(out, key)
			break
		}
	}
	sort.Strings(out)
	return out
}

// relayUnattributedItem 用户列表接口的未归属来源条目。
type relayUnattributedItem struct {
	IP         string `json:"ip"`
	City       string `json:"city,omitempty"`
	ISP        string `json:"isp,omitempty"`
	Proto      string `json:"proto,omitempty"`
	ListenPort int    `json:"listen_port"`
	LastSeen   int64  `json:"last_seen"`
	RemoteAddr string `json:"remote_addr,omitempty"`
	RemotePort int    `json:"remote_port,omitempty"`
	NodeName   string `json:"node_name,omitempty"`
}

// relayUnattributedList 近期（5 分钟内）未归属的中转入口
// 来源，供在线统计页第三方连接区下方小列表展示。
func (s *Server) relayUnattributedList(now time.Time) []relayUnattributedItem {
	out := []relayUnattributedItem{}
	if s.conns == nil {
		return out
	}
	for _, r := range s.conns.connsOf(relayUnattributedKey, now) {
		if now.Unix()-r.LastSeen > int64(userOnlineWindow/time.Second) {
			continue
		}
		out = append(out, relayUnattributedItem{
			IP: r.IP, City: r.City, ISP: r.ISP, Proto: r.Protocol,
			ListenPort: r.RelayPort, LastSeen: r.LastSeen,
			RemoteAddr: r.RemoteAddr, RemotePort: r.RemotePort,
			NodeName: r.NodeName,
		})
	}
	return out
}

// healStoredLocations 存量记录自愈（v1.4.109，展示前调用）：
//   - 设备与连接记录的 city/isp 按修正后的解析口径重查
//     （旧版字段错位存下的「移动/CN」类数据就地修正）。
//   - 节点侧连接记录按当前中转 IP 集合重判 via_relay：
//     命中清 city/isp 标经中转（域名登记的中转机靠
//     machine_ip 快照命中，见 relayIPSet）；不再命中则
//     恢复查城市。Source=relay 的采集记录有真实来源城市，
//     只重查城市、绝不清掉。
//
// 有变化才落盘；每次列表读取都跑，记录量小、离线库查询便宜。
func (s *Server) healStoredLocations() {
	if s.devices != nil {
		s.devices.recomputeLocations(s.ipLocation)
	}
	if s.conns == nil {
		return
	}
	relayIPs := s.relayIPSet()
	s.conns.recomputeLocations(func(r *userConnRec) bool {
		if r.Source == "relay" {
			city, isp := s.ipLocation(r.IP)
			if r.City != city || r.ISP != isp || !r.ViaRelay {
				r.City, r.ISP, r.ViaRelay = city, isp, true
				return true
			}
			return false
		}
		if relayIPs[r.IP] {
			if !r.ViaRelay || r.City != "" || r.ISP != "" {
				r.ViaRelay, r.City, r.ISP = true, "", ""
				return true
			}
			return false
		}
		city, isp := s.ipLocation(r.IP)
		if r.ViaRelay || r.City != city || r.ISP != isp {
			r.ViaRelay, r.City, r.ISP = false, city, isp
			return true
		}
		return false
	})
}
