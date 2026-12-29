package insights

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type Report struct {
	Source, Gateway        string
	Usage, Quota, Complete bool
	Total                  *Totals
	Accounts               []*Account
	Catalog                *int
	Groups                 int
}
type Totals struct {
	Calls                   *int64
	Input, Output, Unpriced int64
	Cost                    float64
}

func (t Totals) valid() bool {
	return t.Calls != nil && *t.Calls >= 0 && t.Input >= 0 && t.Output >= 0 && t.Unpriced >= 0 && t.Unpriced <= *t.Calls && t.Cost >= 0
}

type Account struct {
	Provider, Label string
	Plan            string
	Enabled         *bool
	Unmatched       bool
	Totals
	ReadAt  string
	Stale   bool
	Windows []Window
	Balance string
}
type Window struct {
	Name, ResetsAt string
	Used           *float64
	Amount, Limit  *float64
	Unit           string
	Unlimited      bool
}
type profile struct {
	Provider, Pin, Label, User, Plan string
	On                               *bool
}
type subscription struct {
	Provider, Account string
	Totals
}
type allowance struct {
	Provider, Pin, ReadAt, Plan, User string
	Error, ReadError, ReadDeferred    any
	Balance                           any
	Windows                           []struct {
		Name, ResetsAt, Unit                     string
		Used, Amount, Limit                      *float64
		Text, Balance, BalanceText, NotReadSince any
		Unlimited                                bool
	}
}

// Display labels stay in the authenticated workbench. Do not use a pin, opaque
// provider ID, API key or free-form diagnostic as a fallback account name.
// Keep bounded Unicode sets out of the regexp compiler. The standalone
// executable also starts for every status update and tool connection.
func validChars(s, extra string, maxLen int) bool {
	if s == "" || utf8.RuneCountInString(s) > maxLen {
		return false
	}
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsNumber(r) && !strings.ContainsRune(extra, r) {
			return false
		}
	}
	return true
}

func validEmail(s string) bool {
	user, domain, ok := strings.Cut(s, "@")
	dot := strings.LastIndexByte(domain, '.')
	if !ok || dot <= 0 || !validChars(user, "._%+-", 64) || !validChars(domain[:dot], ".-", 160) {
		return false
	}
	suffix := domain[dot+1:]
	n := utf8.RuneCountInString(suffix)
	return n >= 2 && n <= 24 && strings.IndexFunc(suffix, func(r rune) bool { return !unicode.IsLetter(r) }) < 0
}

var maskedKeyPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,8}…([A-Za-z0-9_-]{4})$`)
var numericPattern = regexp.MustCompile(`^\+?[0-9]{7,24}$`)
var secretPattern = regexp.MustCompile(`(?i)^(sk[-_]|key[-_]|bearer |gh[pousr]_|api[-_]?key)|[a-z0-9_-]{25,}`)

func displayName(raw, pin string, reveal bool) string {
	t := strings.TrimSpace(raw)
	if t == "" || t == pin || len(t) > 160 {
		return ""
	}
	if m := maskedKeyPattern.FindStringSubmatch(t); m != nil {
		return "密钥尾号 " + m[1]
	}
	if secretPattern.MatchString(t) {
		return ""
	}
	if validEmail(t) {
		if reveal {
			return t
		}
		user, domain, _ := strings.Cut(t, "@")
		chars := []rune(user)
		if len(chars) < 4 {
			return string(chars[:1]) + "•••@" + domain
		}
		return string(chars[:2]) + "•••" + string(chars[len(chars)-1:]) + "@" + domain
	}
	if numericPattern.MatchString(t) {
		return "尾号 " + t[len(t)-4:]
	}
	if validChars(t, " _().·*…•-", 48) {
		return t
	}
	return ""
}

func identify(row *Account, raw, pin string, reveal bool) {
	if name := displayName(raw, pin, reveal); name != "" {
		row.Label = name
	}
}

var moneyPattern = regexp.MustCompile(`^≈?([A-Z]{0,3}[$¥￥£€]?)\s*[0-9,]{1,14}(\.[0-9]{1,8})?\s*(USD|CNY|元|[Cc]redits|积分)?$`)

func label(s, fallback string) string {
	if validChars(s, " ./%_()-", 48) {
		return s
	}
	return fallback
}
func stamp(s string) string {
	if _, err := time.Parse(time.RFC3339, s); err == nil {
		return s
	}
	return ""
}

func fillQuota(row *Account, q allowance) {
	row.ReadAt = stamp(q.ReadAt)
	if row.Plan == "" {
		row.Plan = label(q.Plan, "")
	}
	row.Stale = q.Error != nil || q.ReadError != nil || q.ReadDeferred != nil
	if b, ok := q.Balance.(string); ok && moneyPattern.MatchString(b) {
		row.Balance = b
	}
	for _, v := range q.Windows {
		if v.Text != nil && !v.Unlimited {
			continue
		}
		used := v.Used
		if v.Limit != nil && *v.Limit > 0 && v.Amount != nil {
			percent := *v.Amount / *v.Limit * 100
			used = &percent
		} else if (v.Balance != nil || v.BalanceText != nil) && (v.Limit == nil || *v.Limit <= 0) {
			continue
		}
		if v.NotReadSince != nil || used == nil || *used < 0 || *used > 1e6 || math.IsNaN(*used) {
			used = nil
		}
		w := Window{Name: label(v.Name, "额度"), ResetsAt: stamp(v.ResetsAt), Used: used, Unlimited: v.Unlimited}
		if used != nil && v.Amount != nil && v.Limit != nil && *v.Limit > 0 {
			w.Amount, w.Limit, w.Unit = v.Amount, v.Limit, label(v.Unit, "")
		}
		row.Windows = append(row.Windows, w)
		if len(row.Windows) >= 16 {
			break
		}
	}
}

// The gateway reports usage by provider + label, whereas quotas are keyed by pin.
// Never attribute a shared label to one of several accounts or forward a pin.
func merge(profiles []profile, quotas []allowance, usage []subscription, reveal bool) []*Account {
	type key struct{ provider, id string }
	byPin := map[key]*Account{}
	labels := map[key][]*Account{}
	addLabel := func(row *Account, provider, alias string) {
		if alias == "" {
			return
		}
		k := key{provider, alias}
		for _, seen := range labels[k] {
			if row == seen {
				return
			}
		}
		labels[k] = append(labels[k], row)
	}
	counts := map[string]int{}
	out := []*Account{}
	create := func(provider string) *Account {
		p := label(provider, "其他来源")
		counts[p]++
		row := &Account{Provider: p, Label: fmt.Sprintf("账户 %02d", counts[p])}
		out = append(out, row)
		return row
	}
	sort.SliceStable(profiles, func(i, j int) bool { return profiles[i].Pin < profiles[j].Pin })
	for _, p := range profiles {
		id := key{p.Provider, p.Pin}
		if p.Pin == "" || byPin[id] != nil {
			continue
		}
		row := create(p.Provider)
		byPin[id] = row
		row.Plan = label(p.Plan, "")
		row.Enabled = p.On
		identify(row, p.User, p.Pin, reveal)
		identify(row, p.Label, p.Pin, reveal)
		addLabel(row, p.Provider, p.Label)
		addLabel(row, p.Provider, p.User)
	}
	for _, q := range quotas {
		row := byPin[key{q.Provider, q.Pin}]
		if row == nil {
			row = create(q.Provider)
			identify(row, q.User, q.Pin, reveal)
		}
		addLabel(row, q.Provider, q.User)
		fillQuota(row, q)
	}
	for _, u := range usage {
		if !u.valid() {
			continue
		}
		var row *Account
		if matches := labels[key{u.Provider, u.Account}]; len(matches) == 1 && matches[0].Calls == nil {
			row = matches[0]
		} else {
			row = create(u.Provider)
			row.Unmatched = true
			identify(row, u.Account, "", reveal)
		}
		row.Totals = u.Totals
	}
	seen := map[key]int{}
	for _, row := range out {
		id := key{row.Provider, row.Label}
		seen[id]++
		if seen[id] > 1 {
			row.Label += fmt.Sprintf(" · %d", seen[id])
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].Calls, out[j].Calls
		return a != nil && (b == nil || *a > *b)
	})
	return out
}
