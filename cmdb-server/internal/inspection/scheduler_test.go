package inspection

import (
	"testing"
	"time"
)

// 到期任务的挑选逻辑原先和「取执行槽位」挤在同一个事务循环里：
// 槽位一满，扫描协程就阻塞在 sem 上，手里还握着未提交的事务与连接。
// 现在先收齐后再统一启动，这里固定住「收齐」这一步的判定：
// 同一分钟内到期的全部任务都必须被选中，不能只拿第一个就停。
func TestMatchCronSelectsEveryDueTaskInTheMinute(t *testing.T) {
	now := time.Date(2026, 12, 13, 10, 30, 0, 0, time.Local)

	cases := []struct {
		schedule string
		want     bool
	}{
		{"*/5 * * * *", true},  // 30 分是 5 的倍数
		{"30 10 * * *", true},  // 精确命中
		{"31 10 * * *", false}, // 分钟不同
		{"*/7 * * * *", false}, // 30 不是 7 的倍数
		{"manual", false},      // 手工任务不参与调度
		{"", false},            // 空表达式不参与调度
		{"* * * * * *", false}, // 6 段（秒级）不支持，不能误判为到期
	}
	for _, c := range cases {
		if got := matchCron(c.schedule, now); got != c.want {
			t.Errorf("matchCron(%q) = %v, want %v", c.schedule, got, c.want)
		}
	}
}
