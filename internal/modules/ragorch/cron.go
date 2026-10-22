package ragorch

// 本文件 = 标准 5 段 cron 表达式解析与「下一次触发时刻」计算（纯逻辑、零依赖、便于单测）。
//
// 规划里定时触发器原只支持极简 `*/N * * * *`（见 §25 的诚实偏差）；本文件补齐通用 cron：
// 字段顺序「分 时 日 月 周」，取值 `*` / `*/n` / `a` / `a-b` / `a-b/n` / 逗号列表；
// 周（dow）0-6 且 0 与 7 均表示周日。日与周同时受限时按「或」匹配（Vixie cron 惯例）。
// 计算粒度为「分钟」。

import (
	"strconv"
	"strings"
	"time"
)

type cronSpec struct {
	minutes [60]bool
	hours   [24]bool
	doms    [32]bool
	months  [13]bool
	dows    [7]bool
	domAny  bool
	dowAny  bool
}

// cronValid 校验表达式是否为受支持的 5 段 cron。
func cronValid(expr string) bool {
	_, ok := parseCron(expr)
	return ok
}

// cronNext 返回严格晚于 from 的下一次触发时刻；无解（如 2 月 30 日）返回 false。
func cronNext(from time.Time, expr string) (time.Time, bool) {
	spec, ok := parseCron(expr)
	if !ok {
		return time.Time{}, false
	}
	loc := from.Location()
	d := time.Date(from.Year(), from.Month(), from.Day(), from.Hour(), from.Minute(), 0, 0, loc).Add(time.Minute)
	end := d.AddDate(5, 0, 0)
	for d.Before(end) {
		if !spec.months[int(d.Month())] {
			d = time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, loc).AddDate(0, 1, 0)
			continue
		}
		if !cronDayMatch(spec, d) {
			d = time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, 1)
			continue
		}
		startHour := d.Hour()
		for hour := startHour; hour < 24; hour++ {
			if !spec.hours[hour] {
				continue
			}
			startMin := 0
			if hour == startHour {
				startMin = d.Minute()
			}
			for minute := startMin; minute < 60; minute++ {
				if spec.minutes[minute] {
					return time.Date(d.Year(), d.Month(), d.Day(), hour, minute, 0, 0, loc), true
				}
			}
		}
		d = time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, 1)
	}
	return time.Time{}, false
}

func cronDayMatch(spec *cronSpec, d time.Time) bool {
	domHit := spec.doms[d.Day()]
	dowHit := spec.dows[int(d.Weekday())]
	switch {
	case spec.domAny && spec.dowAny:
		return true
	case spec.domAny:
		return dowHit
	case spec.dowAny:
		return domHit
	default:
		return domHit || dowHit
	}
}

func parseCron(expr string) (*cronSpec, bool) {
	f := strings.Fields(strings.TrimSpace(expr))
	if len(f) != 5 {
		return nil, false
	}
	s := &cronSpec{}
	if !parseCronField(f[0], 0, 59, func(v int) { s.minutes[v] = true }) {
		return nil, false
	}
	if !parseCronField(f[1], 0, 23, func(v int) { s.hours[v] = true }) {
		return nil, false
	}
	if !parseCronField(f[2], 1, 31, func(v int) { s.doms[v] = true }) {
		return nil, false
	}
	if !parseCronField(f[3], 1, 12, func(v int) { s.months[v] = true }) {
		return nil, false
	}
	if !parseCronField(f[4], 0, 7, func(v int) { s.dows[v%7] = true }) {
		return nil, false
	}
	s.domAny = f[2] == "*"
	s.dowAny = f[4] == "*"
	return s, true
}

// parseCronField 解析单个字段（逗号列表 + 步长 + 区间），命中值经 set 写入。
func parseCronField(field string, lo, hi int, set func(int)) bool {
	if strings.TrimSpace(field) == "" {
		return false
	}
	for _, term := range strings.Split(field, ",") {
		term = strings.TrimSpace(term)
		if term == "" {
			return false
		}
		step := 1
		body := term
		hasStep := false
		if i := strings.Index(term, "/"); i >= 0 {
			hasStep = true
			body = term[:i]
			n, err := strconv.Atoi(term[i+1:])
			if err != nil || n <= 0 {
				return false
			}
			step = n
		}
		start, end := 0, 0
		switch {
		case body == "*":
			start, end = lo, hi
		case strings.Contains(body, "-"):
			j := strings.Index(body, "-")
			a, err1 := strconv.Atoi(body[:j])
			b, err2 := strconv.Atoi(body[j+1:])
			if err1 != nil || err2 != nil {
				return false
			}
			start, end = a, b
		default:
			v, err := strconv.Atoi(body)
			if err != nil {
				return false
			}
			if hasStep {
				start, end = v, hi
			} else {
				start, end = v, v
			}
		}
		if start < lo || end > hi || start > end {
			return false
		}
		for v := start; v <= end; v += step {
			set(v)
		}
	}
	return true
}
