package server

import (
	"orbit/internal/model"
	"regexp"
	"slices"
	"strings"
)

type followUp struct {
	Status   string `json:"status"`
	Progress string `json:"progress"`
	Wait     string `json:"wait,omitempty"`
}

var legacyLookup = regexp.MustCompile(`(?:打开|展示|定位|查看).{0,60}(?:页面|路径|位置)`)
var followIntent = regexp.MustCompile(`告诉我路径|怎么查|在哪里看|哪里能看|定位一下|调出来给我|解释一下|怎么找到|打开.{0,10}页面`)
var reviseIntent = regexp.MustCompile(`重做|重新出|重新生成|改一下|改成|修改|修正|更正|重写|精简|标注出来|修订|重新定稿|重新导出`)
var gatePositive = regexp.MustCompile(`已(?:经)?(?:通过|批准|重连|激活|开通|恢复|确认|回复|收到|解除)|通过了|审核通过|认证通过|确认过了|已完成|已全部|完成了|已上线|已生效|已发布|验证通过`)
var gateNegative = regexp.MustCompile(`仍被|尚未|还未|没有|未通过|未完成|还没|如果|是否|等到|能否|未开通|未收到|仍需|待审核|通过后|确认后|完成后|通过了没|通过了吗|通过了通知`)
var userActionProgress = regexp.MustCompile(`(?:待|请|需要|等)(?:用户|你|您)(?:发送|确认|核对|审核|审批|回复|操作|决定|处理)|(?:请|需要你|待你|等你)(?:发送|确认|核对|审核|审批|回复|操作|决定|处理)`)
var waitProgress = regexp.MustCompile(`等待[^，。；\n]{0,40}?(?:回传|回复|反馈|结果|完成|审核|审批|确认|到账|材料|资料|账本|签字|通知|处理)|等[^，。；\n]{0,30}?(?:回传|回复|反馈|结果|完成)|[^，。；\n]{0,20}(?:仍在|还在|尚在)(?:编制|处理|审核|审批|确认|等待|进行)`)

func meaningfulWait(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	switch s {
	case "无", "暂无", "没有", "无等待", "不等待", "无需等待", "不需要等待", "-":
		return false
	}
	return true
}

func waitClauseFromProgress(s string) string {
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune("，。；;\n", r) }) {
		part = strings.TrimSpace(part)
		if waitProgress.MatchString(part) {
			return part
		}
	}
	return ""
}

// Keep the public status aligned with the panel: waiting in progress text is
// blocked, a user action is decision, and only directly actionable work stays active.
func normalizeWorkStatus(w *judgeWork) {
	if w.Status != "active" {
		return
	}
	if userActionProgress.MatchString(w.Progress) || userActionProgress.MatchString(w.Wait) {
		w.Status = "decision"
		return
	}
	if clause := waitClauseFromProgress(w.Progress); clause != "" {
		w.Status = "blocked"
		if strings.TrimSpace(w.Wait) == "" {
			w.Wait = model.Truncate(clause, 100)
		}
		return
	}
	if meaningfulWait(w.Wait) {
		w.Status = "blocked"
	}
}

// Keep an external hold if a named work completed but a separate wait remains.
func separateHold(wait string, deps []string) bool {
	for _, d := range deps {
		wait = strings.ReplaceAll(wait, d, "")
	}
	wait = strings.Trim(wait, " 等待、和与，。；:：需")
	return strings.Contains(wait, "回复") || strings.Contains(wait, "审批") || strings.Contains(wait, "签字") || strings.Contains(wait, "暂缓") || strings.Contains(wait, "暂停") || strings.Contains(wait, "放款")
}
func monitorSatisfied(name, wait string, refs []int, rows []workSignal) bool {
	if !strings.Contains(name, "检查") && !strings.Contains(name, "监测") && !strings.Contains(name, "监控") {
		return false
	}
	for _, term := range []string{"认证", "审核", "审批", "验证"} {
		if !strings.Contains(name, term) || !strings.Contains(wait, term) {
			continue
		}
		for _, n := range refs {
			s := rows[n-1].Text
			if !gateNegative.MatchString(s) && (strings.Contains(s, "通过"+term) || strings.Contains(s, term+"已通过") || strings.Contains(s, term+"通过了")) {
				return true
			}
		}
	}
	return false
}
func classifyDelivery(w *judgeWork, prev judgeWork, rows []workSignal) {
	var request, body string
	for j, v := range rows {
		if !slices.Contains(w.Evidence, j+1) {
			continue
		}
		if v.Kind == "user" {
			request += v.Text + " "
		}
		body += v.Text + " "
	}
	w.Follow = nil
	w.Ready = ""
	kind := w.Change
	w.Change = ""
	normalizeWorkStatus(w)
	if prev.Title == "" {
		return
	}
	revise := reviseIntent.MatchString(request) && !strings.Contains(request, "不用修改") && !strings.Contains(request, "不要修改")
	if prev.Change == "rework" && request == "" {
		w.Change = "rework"
	}
	if prev.Status == "done" {
		if revise || kind == "rework" && !followIntent.MatchString(request) {
			w.Change = "rework"
			if w.Status == "done" && !slices.ContainsFunc(w.Evidence, func(n int) bool { return rows[n-1].Kind == "assistant" }) {
				w.Status = "active"
			}
			return
		}
		if kind == "followup" || followIntent.MatchString(request) || prev.Follow != nil && request == "" {
			f := &followUp{w.Status, w.Progress, w.Wait}
			if request != "" && w.Status == "done" && !slices.ContainsFunc(w.Evidence, func(n int) bool { return rows[n-1].Kind == "assistant" }) {
				f.Status = "active"
			}
			w.Follow = f
			w.Change = "followup"
			w.Status = "done"
			w.Progress = prev.Progress
			w.Wait = ""
			w.Depends = []string{}
			return
		}
	}
	if prev.Status == "blocked" && len(w.Depends) == 0 && w.Status != "done" && w.Status != "blocked" && prev.Wait != "" {
		if gateNegative.MatchString(body) && !gatePositive.MatchString(body) {
			w.Status = "blocked"
			w.Wait = prev.Wait
			return
		}
		if gatePositive.MatchString(body) && !gateNegative.MatchString(body) && (kind == "released" || w.Status == "active" || w.Status == "decision") {
			w.Status = "decision"
			w.Ready = model.Truncate("原等待条件 · "+strings.TrimRight(prev.Wait, "。； "), 100)
			w.Wait = ""
		}
	}
}
