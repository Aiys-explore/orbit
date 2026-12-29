package server

import (
	"encoding/json"
	"testing"
)

func TestOfficeTemplatesDataBoundary(t *testing.T) {
	e := newTestEnv(t)
	const url = "/api/office-templates"
	template := map[string]any{"name": "结账", "scene": 0, "mode": "audit", "roles": []map[string]string{
		{"agent": "codex", "job": "查现金"},
		{"agent": "minimax-code", "job": "复核"},
	}}
	post := func(want int) {
		t.Helper()
		status, body := e.do(t, "POST", url, template)
		if status != want {
			t.Fatalf("got %d, want %d (%s)", status, want, body)
		}
	}
	template["material"] = "client data"
	post(400)
	delete(template, "material")
	template["mode"] = "unknown"
	post(400)
	template["mode"] = "audit"
	post(200)
	post(409)
	status, body := e.do(t, "GET", url, nil)
	var data []workflow
	if status != 200 || json.Unmarshal(body, &data) != nil || len(data) != 1 || data[0].Name != "结账" || len(data[0].Roles) != 2 || data[0].Roles[1].Job != "复核" {
		t.Fatalf("workflow round trip: %d %s", status, body)
	}
}
