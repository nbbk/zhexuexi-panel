package main

// ---------- 客户端心跳＋设备清单＋IP 城市定位（v1.4.106） ----------
//
// 自家客户端登录用户开着代理时每 60 秒向面板报一次心跳
// （POST /api/v1/client/heartbeat，Bearer 会话令牌鉴权，与登录
// 接口同一监听），面板按订阅用户存设备清单，在线统计页展示
// 设备平台与 IP 所在城市/运营商。只在面板展示。
//
// 硬口径：
//   - 纯新增：老客户端不报心跳一切照常；心跳处理失败只影响
//     本次心跳，不碰登录/订阅等现有客户端 API。
//   - IP 定位只用离线库（ip2region＋纯真 qqwry 双库互校，
//     v1.4.110，见 ip_location.go），绝不把用户 IP 发给第
//     三方在线查询。库嵌入二进制；PANEL_HOME 下放新版
//     ip2region_v4.xdb 或 qqwry.dat 可覆盖对应内置库。
//   - 库缺失/损坏、设备文件损坏时降级为无设备数据，面板其余
//     功能照常启动运行。
//   - 来源 IP 取直连对端（clientIP 现有口径，不信任
//     X-Forwarded-For；面板不经过可信代理）。

import (
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

//go:embed ip2region_v4.xdb
var embeddedIP2RegionXDB []byte

const (
	// deviceHeartbeatThrottle 同设备节流窗口：窗口内重复心跳
	// 只更新内存时间、不写盘。
	deviceHeartbeatThrottle = 30 * time.Second
	// deviceRecordTTL 设备记录保留期：超过未见自动删。
	deviceRecordTTL = 30 * 24 * time.Hour
	// deviceMaxPerUser 每用户设备上限，超了删最久未见的，防刷。
	deviceMaxPerUser = 20
)

// ---------- ip2region xdb 最小解析（只读 v4 库） ----------
//
// xdb 格式（ip2region 官方）：256 字节头（version/indexPolicy/
// createdAt/startIndexPtr/endIndexPtr…），其后向量索引
// 256×256×8 字节（每项 sPtr/ePtr 两个小端 u32），段索引每条
// 14 字节（startIP/endIP 小端 u32、dataLen u16、dataPtr u32），
// 数据区是区域字符串，未知字段为 0。实测内置库（v1.4.109
// 核实）的字段顺序是 "国家|省份|城市|ISP|国家代码"（如
// "中国|广东省|广州市|电信|CN"、"United States|California|
// Mountain View|Google LLC|US"），不是旧注释写的
// "国家|区域|省份|城市|ISP"——按旧顺序取会把 ISP 当城市、
// 国家代码当运营商（真机实测 city="移动"、isp="CN"）。
// parseIPRegion 两种格式都认，见其注释。

type ip2RegionDB struct {
	data []byte
}

func loadIP2RegionDB(panelHome string) *ip2RegionDB {
	// 外部库优先：管理员把新版 ip2region_v4.xdb 放进数据目录
	// 即可更新，不用重编面板。读不到/校验不过就用内置库；
	// 内置库也坏了返回 nil，定位降级为未知。
	if b, err := os.ReadFile(filepath.Join(panelHome, "ip2region_v4.xdb")); err == nil {
		if db := parseIP2RegionDB(b); db != nil {
			return db
		}
	}
	return parseIP2RegionDB(embeddedIP2RegionXDB)
}

func parseIP2RegionDB(b []byte) *ip2RegionDB {
	// 头 256 + 向量索引 512K 是最小完整形态；截断/损坏直接放弃。
	if len(b) < 256+256*256*8 {
		return nil
	}
	return &ip2RegionDB{data: b}
}

// lookup 查 IPv4 的原始区域串；查不到/非 IPv4/库不可用返回 ""。
func (db *ip2RegionDB) lookup(ipStr string) string {
	if db == nil {
		return ""
	}
	ip := net.ParseIP(strings.TrimSpace(ipStr))
	if ip == nil {
		return ""
	}
	ip4 := ip.To4()
	if ip4 == nil {
		return ""
	}
	v := binary.BigEndian.Uint32(ip4)
	il0, il1 := int(ip4[0]), int(ip4[1])
	vecOff := 256 + (il0*256+il1)*8
	if vecOff+8 > len(db.data) {
		return ""
	}
	sPtr := int(binary.LittleEndian.Uint32(db.data[vecOff:]))
	ePtr := int(binary.LittleEndian.Uint32(db.data[vecOff+4:]))
	if sPtr <= 0 || ePtr < sPtr || ePtr+14 > len(db.data) {
		return ""
	}
	lo, hi := 0, (ePtr-sPtr)/14
	for lo <= hi {
		mid := (lo + hi) / 2
		off := sPtr + mid*14
		start := binary.LittleEndian.Uint32(db.data[off:])
		end := binary.LittleEndian.Uint32(db.data[off+4:])
		if v < start {
			hi = mid - 1
			continue
		}
		if v > end {
			lo = mid + 1
			continue
		}
		dataLen := int(binary.LittleEndian.Uint16(db.data[off+8:]))
		dataPtr := int(binary.LittleEndian.Uint32(db.data[off+10:]))
		if dataLen <= 0 || dataPtr < 0 || dataPtr+dataLen > len(db.data) {
			return ""
		}
		return string(db.data[dataPtr : dataPtr+dataLen])
	}
	return ""
}

// ipLocation 把 IP 定位成（城市，运营商）显示串。
// 内网/保留地址显示「内网」，查不到显示「未知」。
func (s *Server) ipLocation(ipStr string) (city, isp string) {
	ip := net.ParseIP(strings.TrimSpace(ipStr))
	if ip == nil {
		return "未知", ""
	}
	if ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
		return "内网", ""
	}
	region, qqLoc := "", ""
	if s.ipDB != nil {
		if s.ipDB.xdb != nil {
			region = s.ipDB.xdb.lookup(ipStr)
		}
		if s.ipDB.qq != nil {
			qqLoc = s.ipDB.qq.lookup(ipStr)
		}
	}
	if region == "" && qqLoc == "" {
		return "未知", ""
	}
	province, city, isp := parseIPRegionFull(region)
	return mergeIPLocation(province, city, isp, qqLoc)
}

// parseIPRegion 把 ip2region 区域串解析成（城市，运营商）。
// 两种字段顺序都认（v1.4.109）：
//   - 内置库实测格式 "国家|省份|城市|ISP|国家代码"（末段是
//     两位大写国家代码，如 CN/US）：城市取第 3 段、运营商
//     取第 4 段。管理员自备的外部库若是同一格式同样适用。
//   - 旧式 "国家|区域|省份|城市|ISP"（末段不是国家代码）：
//     城市取第 4 段、运营商取第 5 段。
//
// 城市为 0/空时退省份，再退国家；城市尾缀「市」去掉显示
// （广州市→广州）。解析不出城市回「未知」。
func parseIPRegion(region string) (city, isp string) {
	_, city, isp = parseIPRegionFull(region)
	return city, isp
}

// parseIPRegionFull 同 parseIPRegion，另返回省份（双库互校
// 比对省份用，v1.4.110）。region 为空时全空。
func parseIPRegionFull(region string) (province, city, isp string) {
	if strings.TrimSpace(region) == "" {
		return "", "", ""
	}
	parts := strings.Split(region, "|")
	get := func(i int) string {
		if i >= 0 && i < len(parts) {
			if v := strings.TrimSpace(parts[i]); v != "0" {
				return v
			}
		}
		return ""
	}
	if len(parts) == 5 && isCountryCode(get(4)) {
		province, city, isp = get(1), get(2), get(3)
	} else if len(parts) >= 5 {
		province, city, isp = get(2), get(3), get(4)
	} else if len(parts) == 4 {
		province, city, isp = get(1), get(2), get(3)
	} else {
		city = get(len(parts) - 1)
	}
	if city == "" {
		city = province
	}
	if city == "" {
		city = get(0)
	}
	if city == "" {
		city = "未知"
	}
	if r := []rune(city); len(r) > 2 && r[len(r)-1] == '市' {
		city = string(r[:len(r)-1])
	}
	return province, city, isp
}

// isCountryCode 末段是不是两位大写字母国家代码（CN/US/AU…）。
func isCountryCode(v string) bool {
	return len(v) == 2 && v[0] >= 'A' && v[0] <= 'Z' && v[1] >= 'A' && v[1] <= 'Z'
}

// ---------- 设备存储 ----------

type userDeviceRec struct {
	DeviceID   string `json:"device_id"`
	Platform   string `json:"platform"`
	AppVersion string `json:"app_version,omitempty"`
	FirstSeen  int64  `json:"first_seen"`
	LastSeen   int64  `json:"last_seen"`
	LastIP     string `json:"last_ip,omitempty"`
	City       string `json:"city,omitempty"`
	ISP        string `json:"isp,omitempty"`
}

// userDeviceStore 按订阅用户 ID 存设备清单，落
// PANEL_HOME/user_devices.json，重启不丢，备份随数据目录走。
// 文件损坏时降级为空表（不影响面板启动）。
type userDeviceStore struct {
	mu   sync.Mutex
	path string
	data map[string][]*userDeviceRec
}

func newUserDeviceStore(path string) *userDeviceStore {
	st := &userDeviceStore{path: path, data: map[string][]*userDeviceRec{}}
	if b, err := os.ReadFile(path); err == nil {
		var m map[string][]*userDeviceRec
		if json.Unmarshal(b, &m) == nil && m != nil {
			st.data = m
		}
	}
	return st
}

func (st *userDeviceStore) saveLocked() {
	b, err := json.MarshalIndent(st.data, "", "  ")
	if err != nil {
		return
	}
	_ = writeFileAtomic(st.path, b, 0o600)
}

// purgeExpiredLocked 删超过保留期未见的设备（惰性清理，心跳与
// 列表读取时顺带做，不起定时任务）。返回是否有删。
func (st *userDeviceStore) purgeExpiredLocked(now time.Time) bool {
	cutoff := now.Add(-deviceRecordTTL).Unix()
	changed := false
	for uid, devs := range st.data {
		kept := devs[:0]
		for _, d := range devs {
			if d != nil && d.LastSeen >= cutoff {
				kept = append(kept, d)
			} else {
				changed = true
			}
		}
		if len(kept) == 0 {
			delete(st.data, uid)
		} else {
			st.data[uid] = kept
		}
	}
	return changed
}

// heartbeat 记录一次心跳。节流窗口内同设备同 IP/平台/版本只
// 更新内存 LastSeen 不写盘。返回是否落盘。
func (st *userDeviceStore) heartbeat(userID string, rec *userDeviceRec, now time.Time) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	changed := st.purgeExpiredLocked(now)
	devs := st.data[userID]
	for _, d := range devs {
		if d.DeviceID == rec.DeviceID {
			sameMeta := d.Platform == rec.Platform && d.AppVersion == rec.AppVersion && d.LastIP == rec.LastIP
			prevSeen := d.LastSeen
			d.LastSeen = now.Unix()
			if !sameMeta {
				d.Platform, d.AppVersion, d.LastIP = rec.Platform, rec.AppVersion, rec.LastIP
				d.City, d.ISP = rec.City, rec.ISP
				changed = true
			} else if now.Unix()-prevSeen >= int64(deviceHeartbeatThrottle/time.Second) {
				// 节流窗口外：把刷新后的 LastSeen 落盘，重启
				// 不丢最近活跃。窗口内只更新内存。
				changed = true
			}
			if changed {
				st.saveLocked()
			}
			return changed
		}
	}
	rec.FirstSeen = now.Unix()
	rec.LastSeen = now.Unix()
	devs = append(devs, rec)
	if len(devs) > deviceMaxPerUser {
		sort.Slice(devs, func(i, j int) bool { return devs[i].LastSeen < devs[j].LastSeen })
		devs = devs[len(devs)-deviceMaxPerUser:]
	}
	st.data[userID] = devs
	st.saveLocked()
	return true
}

// devicesOf 返回某用户的设备清单副本（最近见的在前），顺带
// 清过期。无记录返回空切片。
func (st *userDeviceStore) devicesOf(userID string, now time.Time) []userDeviceRec {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.purgeExpiredLocked(now) {
		st.saveLocked()
	}
	out := []userDeviceRec{}
	for _, d := range st.data[userID] {
		if d != nil {
			out = append(out, *d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LastSeen > out[j].LastSeen })
	return out
}

// recomputeLocations 按当前解析口径重算全部设备记录的
// 城市/运营商（v1.4.109 存量自愈：旧版字段错位存下的
// city/isp 在展示前重查修正，不让错位数据一直挂着）。
// 有变化才落盘，返回改了几条。
func (st *userDeviceStore) recomputeLocations(locate func(ip string) (string, string)) int {
	st.mu.Lock()
	defer st.mu.Unlock()
	changed := 0
	for _, devs := range st.data {
		for _, d := range devs {
			if d == nil || d.LastIP == "" {
				continue
			}
			city, isp := locate(d.LastIP)
			if d.City != city || d.ISP != isp {
				d.City, d.ISP = city, isp
				changed++
			}
		}
	}
	if changed > 0 {
		st.saveLocked()
	}
	return changed
}

// onlineDeviceCount 全部用户当前在线设备数（5 分钟窗口，与
// 在线用户同口径）。
func (st *userDeviceStore) onlineDeviceCount(now time.Time) int {
	st.mu.Lock()
	defer st.mu.Unlock()
	n := 0
	for _, devs := range st.data {
		for _, d := range devs {
			if d != nil && now.Unix()-d.LastSeen <= int64(userOnlineWindow/time.Second) {
				n++
			}
		}
	}
	return n
}

// ---------- 心跳接口 ----------

var validDevicePlatforms = map[string]bool{
	"android": true, "windows": true, "macos": true, "ios": true, "linux": true,
	// v1.4.107：细分设备形态（手机/平板/电视），原样存储、面板
	// 按形态显示；旧值 android/ios 继续接受，不强制迁移。
	"android_phone": true, "android_tablet": true, "android_tv": true,
	"ios_phone": true, "ios_tablet": true,
}

func validDeviceID(id string) bool {
	if len(id) < 8 || len(id) > 64 {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// handleClientHeartbeat POST /api/v1/client/heartbeat
// 鉴权：Authorization: Bearer <sess_ 会话令牌>（requireClientAuth）。
// 只能报自己：用户身份取令牌，请求体里没有用户字段可冒充。
// 管理员令牌没有对应订阅用户，返回 ok 但不记录（客户端不用
// 区分）。失败只影响本次心跳，不碰其它客户端 API。
func (s *Server) handleClientHeartbeat(w http.ResponseWriter, r *http.Request) {
	username, _ := r.Context().Value(clientAuthUsernameKey{}).(string)
	var req struct {
		DeviceID   string `json:"device_id"`
		Platform   string `json:"platform"`
		AppVersion string `json:"app_version"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeJSON(w, 400, errResp("请求格式不对"))
		return
	}
	if !validDeviceID(req.DeviceID) {
		writeJSON(w, 400, errResp("device_id 不合法"))
		return
	}
	platform := strings.ToLower(strings.TrimSpace(req.Platform))
	if !validDevicePlatforms[platform] {
		platform = "other"
	}
	version := strings.TrimSpace(req.AppVersion)
	if len(version) > 32 {
		version = version[:32]
	}
	u := s.findSubUserByUsername(username)
	if u == nil {
		writeJSON(w, 200, map[string]any{"ok": true, "recorded": false})
		return
	}
	ip := clientIP(r)
	city, isp := s.ipLocation(ip)
	now := time.Now()
	// 节流：同设备 30 秒内重复心跳且元数据未变，只更新内存
	// 时间不写盘（heartbeat 内部按元数据变化决定落盘；这里
	// 先查旧记录做窗口判断）。
	if s.devices != nil {
		s.devices.heartbeat(u.ID, &userDeviceRec{
			DeviceID: req.DeviceID, Platform: platform, AppVersion: version,
			LastIP: ip, City: city, ISP: isp,
		}, now)
	}
	writeJSON(w, 200, map[string]any{"ok": true, "recorded": true})
}
