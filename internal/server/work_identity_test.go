package server

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestIdentityRestart(t *testing.T) {
	rows := []historyRow{{Key: "a"}, {Key: "b"}}
	lines := [][]segmentLine{{{At: 1, Role: "user", Text: "A"}, {At: 2, Role: "user", Text: "B"}}, nil}
	q := identityRequest("p", rows, lines, nil)
	prev := applyIdentity("p", rows, q, nil, identityReply{[]identityChange{{0, "new", "A", "wait", "blocked", []int{1}}, {0, "new", "B", "B", "active", []int{2}}}})
	raw, _ := json.Marshal(prev)
	var book map[string]segmentRecord
	if json.Unmarshal(raw, &book) != nil || len(unseenLines(book["a"], lines[0])) != 0 || len(priorSegments(rows[0], "other", book["a"]).Parts) > 0 {
		t.Fatal("cursor or scope")
	}
	lines = [][]segmentLine{{{At: 3, Role: "assistant", Text: "已完成局部验证"}, {At: 4, Role: "assistant", Text: "未完成"}}, {{At: 5, Role: "user", Text: "other"}}}
	q = identityRequest("p", rows, lines, book)
	res := identityReply{[]identityChange{{1, "check", "验证", "OK", "done", []int{1}}, {2, "update", "B2", "未完成", "done", []int{2}}, {1, "update", "A", "bad", "active", []int{3}}}}
	out := applyIdentity("p", rows, q, book, res)
	a := out["a"].Parts
	if len(a) != 2 || len(a[0].Checks) != 1 || a[0].Status != "blocked" || a[1].Title != "B" || a[1].Status == "done" || a[1].ID != prev["a"].Parts[1].ID || len(out["b"].Parts) != 0 || !reflect.DeepEqual(prev, book) {
		t.Fatal(out)
	}
	if !reflect.DeepEqual(out, applyIdentity("p", rows, q, out, res)) {
		t.Fatal("duplicate")
	}
}
func TestIdentityPrior(t *testing.T) {
	p := judgeWork{Title: "客户回复", Status: "blocked", Wait: "新加坡", Depends: []string{}}
	v, e := validateDelta(`{"works":[{"title":"底稿","status":"done","progress":"已核对","evidence":[1],"depends":[],"checkpoint":true,"priorId":"`+judgeHash(p.Title)[:12]+`"}]}`, 1, []judgeWork{p})
	if e != nil || v.Works[0].Title != p.Title || v.Works[0].Wait != p.Wait || v.Works[0].Status != p.Status {
		t.Fatal(e, v)
	}
}
func TestIdentityTags(t *testing.T) {
	s, _, _ := workFixture(t)
	ps, _ := s.workProjects(false)
	ids := []string{ps[0].ID, ps[1].ID}
	r := map[string]any{"Action": "tags", "Keys": []string{"session:a", "work:b"}, "Projects": ids}
	boardRequest(t, s, r, 200)
	boardRequest(t, s, r, 409)
	b := (&Server{}).boardRead()
	if !reflect.DeepEqual(b.ProjectTags["session:a"], ids) || !reflect.DeepEqual(b.ProjectTags["work:b"], ids) || len(b.Links)+len(b.Choices)+len(b.Cards) != 0 {
		t.Fatal(b)
	}
}
