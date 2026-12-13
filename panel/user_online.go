package main

// ---------- 在线用户统计＋离线时长（v1.4.104，第一档） ----------
//
// 数据来源：agent 每 60 秒上报每人流量增量（后端节点上报
// handleNodeBackendTraffic、老 agent 推送 handleNodePush），中转
// 采样 sampleUserTraffic 同理。面板在记账的同一条链上判定：原始
// 增量 > 0 就把该订阅的「最近活跃时间」刷新到面板接收时刻。
// 时间戳存在 user_traffic.json 的 userTrafficRec.LastActiveAt，
// 面板重启不丢；不动 agent、不动客户端、不新增轮询/后台任务。
//
// 口径：
//   - 在线 = 最近 5 分钟内有流量增量。开着代理但完全没流量的，
//     5 分钟后算离线——界面文案用「最近活跃」口径，不冒充严格在线。
//   - 离线时长 = 现在 − 最近活跃；从未活跃（LastActiveAt=0）
//     显示「从未活跃」。
//   - A/B/C 链接流量都算（都在落地计数），不区分；倍率不影响
//     判定（按乘倍率前的原始增量判，见两个 handler 里的
//     markActiveBatch 调用；记账函数内部的判定是兜底）。
//   - 节点失联期间没有上报，活跃时间不刷新；离线时长会把失联
//     那段也算进去，口径说明放界面感叹号弹窗。
//   - 计数回退（节点重启计数归零）：中转采样走 deltaCounter，
//     回退那轮增量按 0 算、不误判活跃；agent 上报的是增量本身，
//     负增量在 handler 里已被拒绝。

import (
	"fmt"
	"time"
)

// userOnlineWindow 在线判定窗口：最近这么久内有流量增量算在线。
const userOnlineWindow = 5 * time.Minute

// markActiveBatch 把一批订阅的最近活跃时间刷新到 at（面板接收
// 时刻），一次落盘。keys 里重复/空串无害。generic 节点总量不是
// 订阅用户，不记活跃。
func (t *userTrafficStore) markActiveBatch(keys []string, at time.Time) {
	if len(keys) == 0 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	changed := false
	for _, key := range keys {
		if key == "" || key == nodeAgentGenericUserID {
			continue
		}
		rec, ok := t.data[key]
		if !ok || rec == nil {
			rec = &userTrafficRec{LastCounters: map[string][2]int64{}}
			t.data[key] = rec
		}
		if rec.LastCounters == nil {
			rec.LastCounters = map[string][2]int64{}
		}
		if rec.LastActiveAt != at.Unix() {
			rec.LastActiveAt = at.Unix()
			changed = true
		}
	}
	if changed {
		t.saveLocked()
	}
}

// lastActiveOf 只读某订阅的最近活跃时间（unix 秒，0 = 从未活跃；
// 不建新记录）。
func (t *userTrafficStore) lastActiveOf(key string) int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	if rec, ok := t.data[key]; ok && rec != nil {
		return rec.LastActiveAt
	}
	return 0
}

// userOnlineAt 按口径判定某订阅在 now 时刻是否在线。
func userOnlineAt(lastActiveAt int64, now time.Time) bool {
	if lastActiveAt <= 0 {
		return false
	}
	return now.Unix()-lastActiveAt <= int64(userOnlineWindow/time.Second)
}

// onlineUserCounts 数当前在线订阅用户数与总订阅用户数（首页
// 统计卡与用户列表共用同一口径）。只数订阅用户（SubUsers），
// 独立合并订阅不在内。
func (s *Server) onlineUserCounts(now time.Time) (online, total int) {
	online, total, _, _ = s.onlineStatsCounts(now)
	return online, total
}

// onlineStatsCounts 在线统计页三卡共用计数（v1.4.105）：当前在线、
// 总用户、今日活跃、从未活跃。今日活跃 = 最近活跃时间在服务器
// 本地时区今天零点之后（含零点整）；从未活跃 = 从没记过活跃
// 时间。只数订阅用户，口径与 onlineUserCounts 一致。
func (s *Server) onlineStatsCounts(now time.Time) (online, total, todayActive, neverActive int) {
	total = len(s.cfg.SubUsers)
	y, m, d := now.Date()
	dayStart := time.Date(y, m, d, 0, 0, 0, 0, now.Location()).Unix()
	for _, u := range s.cfg.SubUsers {
		la := s.userTraffic.lastActiveOf(userSubKey("subuser", u.ID))
		if la <= 0 {
			neverActive++
			continue
		}
		if userOnlineAt(la, now) {
			online++
		}
		if la >= dayStart {
			todayActive++
		}
	}
	return online, total, todayActive, neverActive
}

// offlineDurationText 离线时长人话（与前端 fmtOfflineDur 同口径，
// 测试锁两边一致）：从未活跃 / 离线 X 分钟 / X 小时 / X 天。
func offlineDurationText(lastActiveAt int64, now time.Time) string {
	if lastActiveAt <= 0 {
		return "从未活跃"
	}
	sec := now.Unix() - lastActiveAt
	if sec <= int64(userOnlineWindow/time.Second) {
		return "在线"
	}
	switch {
	case sec < 3600:
		return fmt.Sprintf("离线 %d 分钟", sec/60)
	case sec < 86400:
		return fmt.Sprintf("离线 %d 小时", sec/3600)
	default:
		return fmt.Sprintf("离线 %d 天", sec/86400)
	}
}
