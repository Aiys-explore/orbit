package server

import (
	"regexp"
	"strconv"
	"strings"
)

var episodeRange = regexp.MustCompile(`[0-9一二三四五六七八九十][-和与]`)
var episodeID = regexp.MustCompile(`第?([0-9一二三四五六七八九十]+)集`)

func episodeNumber(title string) int {
	matches := episodeID.FindAllStringSubmatch(title, -1)
	if len(matches) != 1 {
		return 0
	}
	n := matches[0][1]
	if v, e := strconv.Atoi(n); e == nil {
		return v
	}
	for i := 1; i < 100; i++ {
		digits := []rune("零一二三四五六七八九")
		key := ""
		if i >= 20 {
			key += string(digits[i/10])
		}
		if i >= 10 {
			key += "十"
		}
		if i%10 != 0 {
			key += string(digits[i%10])
		}
		if key == n {
			return i
		}
	}
	return 0
}
func sameProduction(a, b, goal string) bool {
	if batch := nativeBatch(a); batch != "" {
		return batch == nativeBatch(b)
	}
	if n := episodeNumber(a); n > 0 && n == episodeNumber(b) && n == episodeNumber(goal) {
		return !strings.ContainsAny(a+b, "、至~～") && !episodeRange.MatchString(a+b)
	}
	return false
}
func groupAnswers(rows []historyRow, answers []routeAnswer, changes map[string]routeDecision) {
	for i, a := range answers {
		if a.Group <= 0 || a.Group > len(rows) || a.Group == i+1 {
			continue
		}
		leader := rows[a.Group-1]
		x := rows[i]
		d, l := changes[x.Key], changes[leader.Key]
		if x.Project != leader.Project || d.Action != "new" || l.Action != "new" {
			continue
		}
		if a.Confidence < 95 || answers[a.Group-1].Confidence < 95 || d.Goal != l.Goal || !sameProduction(x.Title, leader.Title, l.Goal) {
			d.Action = "hold"
			d.Why = "合并依据不足，请核对交付目标"
			changes[x.Key] = d
			if l.Group == "" {
				l.Action = "hold"
				l.Why = d.Why
				changes[leader.Key] = l
			}
			continue
		}
		group := "joint:" + judgeHash(leader.Key)
		if batch := nativeBatch(x.Title); batch != "" {
			group = "batch:" + batch
		}
		d.Group = group
		l.Group = group
		changes[x.Key] = d
		changes[leader.Key] = l
	}
}
