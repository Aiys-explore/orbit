package insights

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDisplayNames(t *testing.T) {
	for _, s := range []string{"privatepin", "sk-not-a-real-token", "<script>", "https://example.invalid", "Bearer xx"} {
		if displayName(s, "privatepin", true) != "" {
			t.Fatal("rejected value leaked")
		}
	}
	if displayName("sk-x…Demo", "", true) != "密钥尾号 Demo" {
		t.Fatal("masked account suffix")
	}
	const mail = "example@sample.invalid"
	if displayName(mail, "a", true) != mail || strings.Contains(displayName(mail, "a", false), "example") {
		t.Fatal("email privacy")
	}
	if displayName("123456789", "", true) != "尾号 6789" {
		t.Fatal("raw numeric id")
	}
	n := int64(1)
	rows := merge([]profile{{Provider: "vendor", Pin: "secret1", Label: "工作", User: mail, Plan: "Plus"}}, nil, []subscription{{"vendor", mail, Totals{Calls: &n}}}, false)
	if len(rows) != 1 || rows[0].Label != "工作" || rows[0].Plan != "Plus" || rows[0].Calls == nil {
		t.Fatal("alias mapping")
	}
	b, _ := json.Marshal(rows)
	if strings.Contains(string(b), "secret1") || strings.Contains(string(b), mail) {
		t.Fatal("private data leaked")
	}
}
