package main

// ---------- IP 定位精度提升：双离线库互校（v1.4.110） ----------
//
// 背景：单用 ip2region 时，部分运营商移动网络段被标到外地
// （实测深圳移动出口被标北京）。评估了四个免费离线库
// （ip2region 最新版、纯真 qqwry、DB-IP City Lite、IPIP 免费
// 版）后选定双库互校，评估数据见仓库 NOTICE.md 与更新日志：
//
//   - 纯真 qqwry（社区版 20261209）：国内段省份/城市更细，
//     上述移动段查到广东（省份对、城市空）。只保留位置串
//     压缩嵌入（panel/qqwry_loc.gz，约 2.1MB，140 万段），
//     运营商仍取 ip2region。
//   - ip2region xdb：城市与运营商，境外定位靠它。
//
// 互校口径（ipLocation）：
//   - 纯真查到国内城市：用纯真城市，运营商取 ip2region。
//   - 纯真只有省份：与 ip2region 省份一致时用 ip2region
//     城市；不一致时以纯真省份为准显示省份（不显示可能错
//     的外地城市），运营商为移动/联通/电信时加「运营商
//     出口」注——这类段多为运营商省级出口（CGNAT），离线
//     库只能定到省，硬给城市反而误导。
//   - 纯真查不到/境外：用 ip2region 原结果。
//
// 更新库：数据目录（与 config.json 同目录）放新版
// ip2region_v4.xdb 或 qqwry.dat（纯真原始格式）重启面板即
// 覆盖对应内置库；外部库损坏回退内置库；两库都不可用定位
// 降级「未知」，不影响面板其余功能。绝不把用户 IP 发给
// 第三方在线查询。

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/binary"
	"io"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

//go:embed qqwry_loc.gz
var embeddedQQWryLocGz []byte

// ipLocationDB 双库容器；任一为 nil 时另一库单独工作。
type ipLocationDB struct {
	xdb *ip2RegionDB
	qq  *qqwryDB
}

func loadIPLocationDB(panelHome string) *ipLocationDB {
	db := &ipLocationDB{xdb: loadIP2RegionDB(panelHome)}
	// 外部 qqwry.dat 优先；读不到/解析失败用内置紧凑库。
	if b, err := os.ReadFile(filepath.Join(panelHome, "qqwry.dat")); err == nil {
		db.qq = parseRawQQWry(b)
	}
	if db.qq == nil {
		db.qq = embeddedQQWry()
	}
	if db.xdb == nil && db.qq == nil {
		return nil
	}
	return db
}

// embeddedQQWry 内置紧凑库只解一次、全局共享（只读表）。
// 解析 140 万段不便宜，重复建 Server 时不重解。
var embeddedQQWryOnce sync.Once
var embeddedQQWryDB *qqwryDB

func embeddedQQWry() *qqwryDB {
	embeddedQQWryOnce.Do(func() {
		embeddedQQWryDB = parseCompactQQWry(embeddedQQWryLocGz)
	})
	return embeddedQQWryDB
}

// qqwryDB 纯真位置段表：starts 升序，idx 指向 dict 位置串。
// 段连续覆盖（生成时已核无空洞），查最大 start<=ip 的一段。
type qqwryDB struct {
	starts []uint32
	idx    []uint16
	dict   []string
}

func (db *qqwryDB) lookup(ipStr string) string {
	if db == nil || len(db.starts) == 0 {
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
	i := sort.Search(len(db.starts), func(i int) bool { return db.starts[i] > v }) - 1
	if i < 0 {
		return ""
	}
	return db.dict[db.idx[i]]
}

// parseCompactQQWry 解内置紧凑库（格式见文件头注释与
// gen_compact.py）。任何不一致返回 nil 降级。
func parseCompactQQWry(gz []byte) *qqwryDB {
	r, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return nil
	}
	b, err := io.ReadAll(io.LimitReader(r, 64<<20))
	if err != nil || len(b) < 12 || string(b[:4]) != "QLW1" {
		return nil
	}
	off := 4
	u32 := func() (uint32, bool) {
		if off+4 > len(b) {
			return 0, false
		}
		v := binary.LittleEndian.Uint32(b[off:])
		off += 4
		return v, true
	}
	dictCount, ok := u32()
	if !ok || dictCount == 0 || dictCount > 60000 {
		return nil
	}
	dict := make([]string, 0, dictCount)
	for i := uint32(0); i < dictCount; i++ {
		if off+2 > len(b) {
			return nil
		}
		l := int(binary.LittleEndian.Uint16(b[off:]))
		off += 2
		if off+l > len(b) {
			return nil
		}
		dict = append(dict, string(b[off:off+l]))
		off += l
	}
	rangeCount, ok := u32()
	if !ok || rangeCount == 0 || rangeCount > 4000000 {
		return nil
	}
	db := &qqwryDB{dict: dict}
	db.starts = make([]uint32, 0, rangeCount)
	db.idx = make([]uint16, 0, rangeCount)
	varint := func() (uint32, bool) {
		var v uint32
		for shift := uint(0); shift < 35; shift += 7 {
			if off >= len(b) {
				return 0, false
			}
			c := b[off]
			off++
			v |= uint32(c&0x7f) << shift
			if c&0x80 == 0 {
				return v, true
			}
		}
		return 0, false
	}
	var prev uint32
	for i := uint32(0); i < rangeCount; i++ {
		delta, ok1 := varint()
		di, ok2 := varint()
		if !ok1 || !ok2 || di >= dictCount {
			return nil
		}
		prev += delta
		db.starts = append(db.starts, prev)
		db.idx = append(db.idx, uint16(di))
	}
	return db
}

// parseRawQQWry 解析纯真原始 qqwry.dat（外部覆盖库），只取
// 位置串、相邻同位置合并、GBK 转 UTF-8。格式：头 8 字节
// 首/末索引偏移；索引每条 7 字节（startIP 小端 u32＋记录
// 偏移 3 字节）；记录 endIP u32 后是位置串，模式字节 1/2
// 为重定向。任何越界返回 nil 降级内置库。
func parseRawQQWry(b []byte) *qqwryDB {
	if len(b) < 8 {
		return nil
	}
	first := int(binary.LittleEndian.Uint32(b[0:]))
	last := int(binary.LittleEndian.Uint32(b[4:]))
	if first < 8 || last < first || last+7 > len(b) || (last-first)%7 != 0 {
		return nil
	}
	n := (last-first)/7 + 1
	if n > 4000000 {
		return nil
	}
	cstr := func(off int) ([]byte, bool) {
		if off < 0 || off >= len(b) {
			return nil, false
		}
		end := bytes.IndexByte(b[off:], 0)
		if end < 0 {
			return nil, false
		}
		return b[off : off+end], true
	}
	ptr24 := func(off int) (int, bool) {
		if off+3 > len(b) {
			return 0, false
		}
		return int(b[off]) | int(b[off+1])<<8 | int(b[off+2])<<16, true
	}
	db := &qqwryDB{}
	intern := map[string]uint16{}
	for i := 0; i < n; i++ {
		off := first + i*7
		start := binary.LittleEndian.Uint32(b[off:])
		rec, ok := ptr24(off + 4)
		if !ok || rec+5 > len(b) {
			return nil
		}
		p := rec + 4
		var raw []byte
		switch b[p] {
		case 1:
			np, ok := ptr24(p + 1)
			if !ok || np >= len(b) {
				return nil
			}
			p = np
			if b[p] == 2 {
				cp, ok := ptr24(p + 1)
				if !ok {
					return nil
				}
				raw, ok = cstr(cp)
				if !ok {
					return nil
				}
			} else {
				raw, ok = cstr(p)
				if !ok {
					return nil
				}
			}
		case 2:
			cp, ok := ptr24(p + 1)
			if !ok {
				return nil
			}
			raw, ok = cstr(cp)
			if !ok {
				return nil
			}
		default:
			raw, ok = cstr(p)
			if !ok {
				return nil
			}
		}
		loc := gbkDecode(raw)
		di, seen := intern[loc]
		if !seen {
			if len(db.dict) >= 60000 {
				return nil
			}
			di = uint16(len(db.dict))
			db.dict = append(db.dict, loc)
			intern[loc] = di
		}
		if len(db.idx) > 0 && db.idx[len(db.idx)-1] == di {
			continue
		}
		db.starts = append(db.starts, start)
		db.idx = append(db.idx, di)
	}
	if len(db.starts) == 0 {
		return nil
	}
	return db
}

// gbkDecode GBK 字节转 UTF-8（表见 gbk_table.go）；ASCII
// 直通，表外双字节丢弃。
func gbkDecode(raw []byte) string {
	var sb strings.Builder
	for i := 0; i < len(raw); {
		c := raw[i]
		if c < 0x80 {
			sb.WriteByte(c)
			i++
			continue
		}
		if i+1 < len(raw) {
			if r, ok := gbkDecodeTable[uint16(c)<<8|uint16(raw[i+1])]; ok {
				sb.WriteRune(r)
			}
			i += 2
			continue
		}
		i++
	}
	return sb.String()
}

// parseQQWryLoc 解析纯真位置串「中国–省份–城市…」（分隔符
// 为 en dash –，个别为 -）。非中国或解析不出返回 ok=false。
func parseQQWryLoc(loc string) (province, city string, ok bool) {
	loc = strings.ReplaceAll(loc, "–", "-")
	parts := strings.Split(loc, "-")
	if len(parts) < 2 || strings.TrimSpace(parts[0]) != "中国" {
		return "", "", false
	}
	province = normalizeProvince(parts[1])
	if len(parts) >= 3 {
		city = strings.TrimSpace(parts[2])
		if r := []rune(city); len(r) > 2 && r[len(r)-1] == '市' {
			city = string(r[:len(r)-1])
		}
	}
	if province == "" && city == "" {
		return "", "", false
	}
	return province, city, true
}

// normalizeProvince 省份名归一：去「省/市/自治区」等后缀，
// 使纯真「广东」与 ip2region「广东省」可比。
func normalizeProvince(p string) string {
	p = strings.TrimSpace(p)
	for _, suf := range []string{"维吾尔自治区", "壮族自治区", "回族自治区", "特别行政区", "自治区", "省", "市"} {
		if strings.HasSuffix(p, suf) && len([]rune(p)) > len([]rune(suf)) {
			return strings.TrimSuffix(p, suf)
		}
	}
	return p
}

// mergeIPLocation 双库互校（口径见文件头）。xProvince/xCity/
// xISP 为 ip2region 结果（查不到时 xCity 为「未知」或空），
// qqLoc 为纯真位置串。
func mergeIPLocation(xProvince, xCity, xISP, qqLoc string) (city, isp string) {
	qProvince, qCity, ok := parseQQWryLoc(qqLoc)
	if !ok {
		if xCity == "" {
			return "未知", xISP
		}
		return xCity, xISP
	}
	if qCity != "" {
		return qCity, xISP
	}
	// 纯真只有省份。
	if normalizeProvince(xProvince) == qProvince && xCity != "" && xCity != "未知" {
		return xCity, xISP
	}
	if xCity == "" || xCity == "未知" {
		return qProvince, xISP
	}
	// 两库省份冲突：以纯真省份为准，只显省份；运营商移动
	// 网络段加出口注，说明只能定到省。
	isp = xISP
	for _, carrier := range []string{"移动", "联通", "电信"} {
		if strings.Contains(xISP, carrier) {
			isp = xISP + "（运营商出口）"
			break
		}
	}
	return qProvince, isp
}
