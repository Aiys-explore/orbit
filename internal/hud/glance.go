package hud

import (
	"fmt"
	"math"
	"strings"
	"sync/atomic"
	"time"
)

// GlanceSample holds totals only. Never persist these or include them in the workbench state.
type GlanceSample struct {
	TodayAt int64    `json:"todayAt"`
	Calls   *int64   `json:"calls"`
	Input   *int64   `json:"input"`
	Output  *int64   `json:"output"`
	Cost    *float64 `json:"cost"`
	Used    *float64 `json:"used"`
	ReadAt  int64    `json:"readAt"`
	ResetAt int64    `json:"resetAt"`
}
type glanceReceipt struct {
	GlanceSample
	received time.Time
}
type GlanceStore struct {
	latest atomic.Pointer[glanceReceipt]
	unit   atomic.Pointer[string]
}

func (g *GlanceStore) SetUnit(mode string) { g.unit.Store(&mode) }

type Glance struct {
	Primary, Detail string
	Level           int
}

func (g *GlanceStore) Publish(s GlanceSample, now time.Time) bool {
	for _, n := range []*int64{s.Calls, s.Input, s.Output} {
		if n != nil && (*n < 0 || *n > 9007199254740991 || s.TodayAt <= 0) {
			return false
		}
	}
	if s.Cost != nil && (*s.Cost < 0 || *s.Cost > 1e12 || s.TodayAt <= 0) {
		return false
	}
	if s.Used != nil && (*s.Used < 0 || *s.Used > 1e6 || s.ReadAt <= 0) {
		return false
	}
	if s.TodayAt > now.UnixMilli() || s.ReadAt > now.UnixMilli() || s.ResetAt < 0 || s.ResetAt > 8640000000000000 {
		return false
	}
	g.latest.Store(&glanceReceipt{s, now})
	return true
}

type scale struct {
	factor float64
	suffix string
}

var cnScales = []scale{{1e8, "亿"}, {1e4, "万"}}
var intlScales = []scale{{1e9, "B"}, {1e6, "M"}, {1e3, "K"}}

func scaledValue(n float64, mode string) string {
	var scales []scale
	switch mode {
	case "cn":
		scales = cnScales
	case "intl":
		scales = intlScales
	}
	for i, unit := range scales {
		if n < unit.factor {
			continue
		}
		value := math.Round(n/unit.factor*100) / 100
		if i > 0 && value >= scales[i-1].factor/unit.factor {
			return "1" + scales[i-1].suffix
		}
		return fmt.Sprintf("%s%s", strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", value), "0"), "."), unit.suffix)
	}
	return ""
}

func formatCount(n int64, mode string) string {
	// Preserve the original narrow capsule format until a preference is set.
	if mode == "" {
		for _, u := range intlScales {
			if float64(n) >= u.factor {
				return fmt.Sprintf("%.1f%s", float64(n)/u.factor, u.suffix)
			}
		}
	}
	if v := scaledValue(float64(n), mode); v != "" {
		return v
	}
	return fmt.Sprint(n)
}

func (g *GlanceStore) Read(now time.Time) Glance {
	r := g.latest.Load()
	if r == nil || now.Before(r.received) || now.Sub(r.received) >= 90*time.Second {
		return Glance{}
	}
	mode := ""
	if u := g.unit.Load(); u != nil {
		mode = *u
	}
	var primary, detail []string
	var out Glance
	at := time.UnixMilli(r.TodayAt).In(now.Location())
	if r.TodayAt > 0 && !at.After(now) && now.Sub(at) < 90*time.Second && at.Year() == now.Year() && at.YearDay() == now.YearDay() {
		if r.Input != nil && r.Output != nil {
			primary = append(primary, formatCount(*r.Input+*r.Output, mode)+" Token")
		}
		if r.Cost != nil {
			cost := fmt.Sprintf("约 $%.2f", *r.Cost)
			if scaled := scaledValue(*r.Cost, mode); scaled != "" {
				cost = "约 $" + scaled
			} else if *r.Cost > 0 && *r.Cost < 0.01 {
				cost = "<$0.01"
			}
			primary = append(primary, cost)
		}
		if r.Calls != nil {
			primary = append(primary, formatCount(*r.Calls, mode)+" 次")
		}
		if len(primary) > 0 {
			primary[0] = "今日 " + primary[0]
		}
	}
	if r.Used != nil && now.UnixMilli() >= r.ReadAt && now.Sub(time.UnixMilli(r.ReadAt)) < 24*time.Hour && (r.ResetAt == 0 || r.ResetAt > now.UnixMilli()) {
		pct := math.Floor(*r.Used*10) / 10
		if pct >= 100 {
			out.Level = 2
		} else if pct >= 80 {
			out.Level = 1
		}
		detail = append(detail, fmt.Sprintf("最高已用 %g%%", pct))
		if r.ResetAt > 0 {
			m := int(math.Ceil(time.UnixMilli(r.ResetAt).Sub(now).Minutes()))
			wait := fmt.Sprintf("%d分", m)
			if m >= 60 {
				wait = fmt.Sprintf("%d时%d分", m/60, m%60)
			}
			if m >= 1440 {
				wait = fmt.Sprintf("%d天%d时", m/1440, m%1440/60)
			}
			detail = append(detail, wait+"后重置")
		}
		age := int(now.Sub(time.UnixMilli(r.ReadAt)).Minutes())
		if age >= 60 {
			detail = append(detail, fmt.Sprintf("%d小时前读取", age/60))
		} else if age > 0 {
			detail = append(detail, fmt.Sprintf("%d分前读取", age))
		}
	}
	out.Primary = strings.Join(primary, " · ")
	out.Detail = strings.Join(detail, " · ")
	if out.Primary == "" {
		out.Primary, out.Detail = out.Detail, ""
	}
	return out
}
