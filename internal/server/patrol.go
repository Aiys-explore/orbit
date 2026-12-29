package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"orbit/internal/config"
	"orbit/internal/model"
	"orbit/internal/persist"
)

// Read only the named MiniMax agent's structured findings. Raw email, calendar,
// recipients and unrelated turns never enter the judge input or project files.
type patrolSource struct {
	Key    string
	Scopes map[string]string
	Since  int64
}
type patrolEvent struct {
	At               int64
	Status, Progress string
}
type patrolItem struct {
	Subject                                    string
	Topic                                      string
	Missing                                    bool
	Legs                                       []string
	Anchors                                    []string
	ID, Project, Client, Title, Source, Target string
	Last                                       int64
	Events                                     []patrolEvent
	Checks                                     []string
}
type patrolLog struct {
	Format                      int `json:",omitempty"`
	Fingerprint                 string
	Through                     int64
	Reports, Fragments, Skipped int
	Items                       []patrolItem
}
type patrolCache struct {
	sync.Mutex
	next time.Time

	log patrolLog
}

var flagClock = regexp.MustCompile(`🚩\s*(\d\d-\d\d)\s+(\d\d:\d\d)`)
var invoiceStamp = regexp.MustCompile(`(?i)\binvoice\s+(?:revised\s+)?20\d{6}\b`)
var flagContact = regexp.MustCompile(`(?i)https?://|@|\b[0-9]{7,}\b|密码|验证码|账号|口令|密钥|token|secret`)
var flagMoney = regexp.MustCompile(`(?i)(USD|HKD|SGD|US\$|\$)\s*[\d,.]+[kmb]?\b`)
var flagClient = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9&.-]*(?: (?:Capital|Labs|Partners|Holdings))?)(?:\s|$)`)
var flagWait = regexp.MustCompile(`等.{0,16}?(?:回复|签字|审批|复核|确认|答复)|待(?:放款|付款|签字|审批|复核|确认|回复)|尚未回复|未见付款流程|等待`)
var flagReceived = regexp.MustCompile(`(?:SG|新加坡|团队|对方|客户)\s*(?:团队)?已(?:经)?(?:回复|回信|提供|确认)|已收到.{0,12}(?:回复|回信|材料)`)
var flagClosed = regexp.MustCompile(`^(?:已结清|全部完成|已闭环|已完成并归档|已全部放款)(?:[，。； ]|$)`)
var bankTag = regexp.MustCompile(`\b(?:DBS|HSBC|NAB|UBS|OCBC|CITI|SCB)\b`)

func flagState(progress string) (string, string) {
	switch {
	case strings.Contains(progress, "督促") && strings.Contains(progress, "签字"):
		return "blocked", "催签"
	case flagWait.MatchString(progress):
		return "blocked", flagWait.FindString(progress)
	case flagReceived.MatchString(progress):
		return "decision", "收到回复"
	case flagClosed.MatchString(progress):
		return "done", "明确闭环"
	}
	return "active", "跟进"
}
func flagClean(s string) string {
	s = strings.NewReplacer("*", "", "`", "", "_", " ").Replace(s)
	s = invoiceStamp.ReplaceAllStringFunc(s, func(x string) string {
		if _, err := time.Parse("20060102", x[len(x)-8:]); err == nil {
			return "invoice …"
		}
		return x
	})
	return strings.Join(strings.Fields(flagMoney.ReplaceAllString(s, "…")), " ")
}
func flagProject(ps []workProject, client string) string {
	if len(ps) == 1 {
		return ps[0].ID
	}
	hit := ""
	for _, p := range ps {
		if strings.EqualFold(p.Name, client) {
			return p.ID
		}
		if slices.ContainsFunc(p.History, func(x historyRow) bool {
			return strings.Contains(" "+strings.ToLower(strings.ReplaceAll(x.Title, "｜", " "))+" ", " "+strings.ToLower(client)+" ")
		}) {
			if hit != "" {
				return ""
			}
			hit = p.ID
		}
	}
	return hit
}

type flagFinding struct{ key, client, title, progress, project, leg, subject string }

var flagReply = regexp.MustCompile(`(?i)^(?:(?:re|fw|fwd|回复|转发)[:：]\s*)+`)
var feeTopic = regexp.MustCompile(`(?i)\b(setup|admin|management|subscription|audit|service|custody|legal|registration|advisory) fees?\b`)
var flagPeriod = regexp.MustCompile(`\b(?:I{1,3}|IV|V|VI{1,3}|IX|X|Q[1-4]|20\d\d(?:-\d\d)?|B\d{2})\b`)

func flagTopic(title string) string {
	if f := feeTopic.FindString(title); f != "" {
		return strings.ToLower(f)
	}
	for _, p := range []struct{ key, label string }{{"confirmation", "确认函"}, {"ubo", "受益人声明"}, {"capital call", "缴款通知"}, {"工资", "工资付款"}, {"报表", "报表复核"}, {"batch", "批次跟进"}} {
		if strings.Contains(strings.ToLower(title), p.key) {
			return p.label
		}
	}
	return "跟进"
}

func flagFindings(at int64, body string, ps []workProject) ([]flagFinding, int) {
	var list []flagFinding
	skipped := 0
	for _, line := range strings.Split(body, "\n") {
		left, right, ok := strings.Cut(line, "⇒")
		clock := flagClock.FindStringSubmatch(left)
		if !ok || clock == nil || !strings.Contains(left, "「") {
			continue
		}
		skipped++
		title, progress, ok := strings.Cut(flagClean(right), "：")
		if !ok {
			title, progress, ok = strings.Cut(flagClean(right), ": ")
		}
		title = strings.TrimSpace(title)
		progress, _, _ = strings.Cut(progress, "；发件箱")
		if !ok || strings.TrimSpace(progress) == "" || flagContact.MatchString(title+progress) || len([]rune(title)) > 80 {
			continue
		}
		prefix := flagClient.FindStringSubmatch(title)
		if prefix == nil {
			continue
		}
		client := prefix[1]
		project := flagProject(ps, client)
		if project == "" {
			continue
		}
		date := time.UnixMilli(at)
		year := date.Year()
		if clock[1] > date.Format("01-02") {
			year--
		}
		key := strconv.Itoa(year) + clock[1] + clock[2]
		leg := ""
		// A fee instruction and its individual bank applications form one
		// payment only when the same report supplies the matching umbrella line.
		if feeTopic.MatchString(title) {
			leg = bankTag.FindString(title)
		}
		_, sub, _ := strings.Cut(left, "「")
		sub, _, _ = strings.Cut(sub, "」")
		sub = strings.ToLower(flagReply.ReplaceAllString(strings.TrimSpace(sub), ""))
		if sub == "" {
			continue
		}
		list = append(list, flagFinding{key, client, title, model.Truncate(progress, 155), project, leg, judgeHash(sub)})
		skipped--
	}
	return list, skipped
}
func (a *patrolLog) ingest(key string, at int64, body string, ps []workProject) {
	if at <= a.Through {
		return
	}
	a.Through = at
	if !strings.Contains(model.Truncate(body, 55), "邮箱巡检") {
		return
	}
	a.Reports++
	list, skipped := flagFindings(at, body, ps)
	a.Skipped += skipped
	// Omission is not proof of delivery. Only a full inventory can mark a gap.
	if len(list) > 0 && skipped == 0 && strings.Contains(strings.ReplaceAll(body, " ", ""), "已挂旗提醒（"+strconv.Itoa(len(list))+"组") {
		for i := range a.Items {
			if v := a.Items[i].Events; len(v) > 0 && v[len(v)-1].Status != "done" {
				a.Items[i].Missing = true
			}
		}
	}
	for _, v := range list {
		var legs, details, anchors []string
		topic := flagTopic(v.title)
		isParent := v.leg == "" && feeTopic.MatchString(v.title)
		for _, u := range list {
			if u.client != v.client || u.key[:9] != v.key[:9] || flagTopic(u.title) != topic {
				continue
			}
			if isParent && u.leg != "" && strings.Contains(v.progress, u.leg) {
				legs = append(legs, u.leg)
				details = append(details, u.leg+" · "+u.progress)
				anchors = append(anchors, u.key)
			}
		}
		a.Fragments++
		if v.leg != "" && slices.ContainsFunc(list, func(u flagFinding) bool {
			return u.client == v.client && u.key[:9] == v.key[:9] && u.leg == "" && flagTopic(u.title) == topic && strings.Contains(u.progress, v.leg)
		}) {
			continue
		}
		id := "patrol:" + judgeHash([]string{key, v.project, strings.ToLower(v.client), v.key, topic, strings.Join(flagPeriod.FindAllString(v.title, -1), "/")})
		i := slices.IndexFunc(a.Items, func(it patrolItem) bool {
			return it.ID == id || it.Client == v.client && it.Project == v.project && (slices.Contains(it.Anchors, v.key) || it.Subject == v.subject && strings.EqualFold(it.Title, v.title) && at-it.Last < int64(7*24*time.Hour/time.Millisecond))
		})
		if i < 0 {
			a.Items = append(a.Items, patrolItem{ID: id, Subject: v.subject, Topic: topic, Source: key, Project: v.project, Client: v.client, Title: v.title})
			i = len(a.Items) - 1
		}
		item := &a.Items[i]
		item.Last = at
		item.Missing = false
		if v.leg != "" && slices.Contains(item.Anchors, v.key) {
			for j, b := range item.Checks {
				if b == v.leg && j < len(item.Legs) {
					item.Legs[j] = b + " · " + v.progress
				}
			}
			continue
		}
		if len(legs) > 0 {
			item.Checks = legs
			item.Legs = details
			item.Anchors = anchors
		}
		state, stage := flagState(v.progress)
		if n := len(item.Events); n > 0 {
			last := item.Events[n-1]
			_, prior := flagState(last.Progress)
			if state == last.Status && stage == prior && (state == "blocked" || last.Progress == v.progress) {
				item.Events[n-1].Progress = v.progress
				continue
			}
		}
		item.Events = append(item.Events, patrolEvent{at, state, v.progress})
		item.Events = item.Events[max(0, len(item.Events)-24):]
	}
}

// A client name by itself is insufficient. Require an exact work title, or
// verify the fee type, client and bank legs in the original agent response.
func flagMatch(item patrolItem, p workProject, lookup func(string) string) string {
	hit := ""
	for _, x := range p.History {
		if x.Work == "" || x.Project != item.Project {
			continue
		}
		match := strings.EqualFold(item.Title, x.Goal) || strings.EqualFold(item.Title, x.Title)
		if !match && len(item.Checks) >= 2 && feeTopic.MatchString(item.Title) && strings.Contains(x.Title, "付款") && x.Agent == "minimax-code" && x.At >= item.Events[0].At-int64(48*time.Hour/time.Millisecond) && x.At <= item.Events[0].At+int64(48*time.Hour/time.Millisecond) {
			text := strings.ToLower(lookup(x.Key))
			match = strings.Contains(text, item.Topic) && strings.Contains(" "+text+" ", " "+strings.ToLower(item.Client)+" ")
			for _, bank := range item.Checks {
				match = match && strings.Contains(text, strings.ToLower(bank))
			}
		}
		if match {
			if hit != "" && hit != x.Work {
				return ""
			}
			hit = x.Work
		}
	}
	return hit
}
func patrolEvidence(key string) string {
	id, ok := strings.CutPrefix(key, "minimax-code:")
	if !ok || !historyID.MatchString(id) {
		return ""
	}
	rows, _ := sqliteRows(minimaxStateDBPath(), "SELECT data_json FROM local_runtime_message_rows WHERE session_id="+sqlQuote(id)+" AND role='assistant' AND length(data_json)<65536 AND data_json LIKE '%fee%' AND data_json LIKE '%\"finish_reason\":\"stop\"%' ORDER BY created_at_ms DESC LIMIT 12", 1)
	var result string
	for _, r := range rows {
		var m struct {
			Text   string `json:"msg_content"`
			Finish string `json:"finish_reason"`
		}
		if json.Unmarshal([]byte(r[0]), &m) == nil && m.Finish == "stop" {
			result += " " + m.Text
		}
	}
	return result
}

func patrolRead(src patrolSource, log *patrolLog, ps []workProject) error {
	id, ok := strings.CutPrefix(src.Key, "minimax-code:")
	if !ok || !historyID.MatchString(id) {
		return os.ErrInvalid
	}
	rows, e := sqliteRows(minimaxStateDBPath(), "SELECT created_at_ms,data_json FROM local_runtime_message_rows WHERE session_id="+sqlQuote(id)+" AND created_at_ms>"+strconv.FormatInt(max(log.Through, src.Since), 10)+" AND role='assistant' AND length(data_json)<100000 AND data_json LIKE '%邮箱巡检%' ORDER BY created_at_ms,id LIMIT 120", 2)
	if e != nil {
		return e
	}
	for _, r := range rows {
		at, _ := strconv.ParseInt(r[0], 10, 64)
		var m struct {
			Text   string `json:"msg_content"`
			Finish string `json:"finish_reason"`
		}
		if json.Unmarshal([]byte(r[1]), &m) != nil || m.Finish != "stop" {
			continue
		}
		log.ingest(src.Key, at, m.Text, ps)
	}
	return nil
}
func (s *Server) syncPatrol() {
	if _, err := os.Stat(filepath.Join(config.DataDir(), "patrol-source.json")); err != nil {
		return
	}
	s.patrol.Lock()
	due := time.Now().After(s.patrol.next)
	s.patrol.Unlock()
	if !due {
		return
	}
	ps, e := s.workProjects(true)
	if e != nil {
		return
	}
	out := workSnapshot{Projects: ps, Board: s.boardRead()}
	s.attachHistory(&out)
	s.attachPatrol(&out)
}
func (s *Server) attachPatrol(out *workSnapshot) {
	b := out.Board
	cfg, e := os.ReadFile(filepath.Join(config.DataDir(), "patrol-source.json"))
	var src patrolSource
	if e != nil || json.Unmarshal(cfg, &src) != nil || src.Since <= 0 || !b.allowed(src.Key) || b.Links[src.Key].Project != "" {
		return
	}
	v, _ := s.reviewSettings()
	if !v.Enabled {
		return
	}
	var ps []workProject
	for _, p := range out.Projects {
		if scope := src.Scopes[p.ID]; scope != "" && scope == judgeScope(p) && scope == v.Scopes[p.ID] && p.HistoryEnabled {
			ps = append(ps, p)
		}
	}
	if len(ps) == 0 || len(ps) != len(src.Scopes) {
		return
	}
	cache := &s.patrol
	cache.Lock()
	defer cache.Unlock()
	path := filepath.Join(config.DataDir(), "patrol-log.json")
	fp := judgeHash(src)
	if cache.log.Fingerprint != fp {
		var a patrolLog
		if data, err := os.ReadFile(path); err == nil {
			if json.Unmarshal(data, &a) != nil || a.Fingerprint != fp {
				return
			}
		} else if !os.IsNotExist(err) {
			return
		}
		a.Fingerprint = fp
		cache.log = a
		cache.next = time.Time{}
	}
	if time.Now().After(cache.next) {
		cache.next = time.Now().Add(20 * time.Second)
		raw, _ := json.Marshal(cache.log)
		var next patrolLog
		if json.Unmarshal(raw, &next) != nil {
			return
		}
		// Revisit recent reports once for previously rejected date-stamped attachments.
		// Keep existing items and their IDs, never replay old progress over them.
		upgraded := false
		if next.Format == 0 {
			if next.Through > 0 {
				since := src
				since.Since = max(src.Since, next.Through-int64(48*time.Hour/time.Millisecond))
				recent := patrolLog{}
				if err := patrolRead(since, &recent, ps); err != nil {
					return
				}
				for _, it := range recent.Items {
					if !slices.ContainsFunc(next.Items, func(old patrolItem) bool {
						return old.ID == it.ID || old.Project == it.Project && old.Subject == it.Subject && old.Title == it.Title
					}) {
						next.Items = append(next.Items, it)
					}
				}
			}
			next.Format = 1
			upgraded = true
		}
		if patrolRead(src, &next, ps) != nil {
			upgraded = false
			next = cache.log
			next.Items = slices.Clone(next.Items)
		}
		changed := upgraded || next.Through != cache.log.Through
		for i, it := range next.Items {
			if len(it.Events) == 0 || it.Target != "" {
				continue
			}
			for _, p := range ps {
				if p.ID == it.Project {
					if id := flagMatch(it, p, patrolEvidence); id != "" && b.Cards[it.ID].Project == "" && len(b.ProjectTags["work:"+it.ID]) == 0 {
						next.Items[i].Target = id
						changed = true
					}
				}
			}
		}
		if changed && persist.WriteCompactJSON(path, next) == nil {
			cache.log = next
		}
	}
	for _, it := range cache.log.Items {
		if it.Source != src.Key || len(it.Events) == 0 {
			continue
		}
		for i := range out.Projects {
			p := &out.Projects[i]
			if p.ID != it.Project || src.Scopes[p.ID] == "" {
				continue
			}
			if it.Target != "" && !slices.ContainsFunc(p.History, func(h historyRow) bool { return h.Work == it.Target }) {
				continue
			}
			p.Patrol = append(p.Patrol, it)
		}
	}
}
