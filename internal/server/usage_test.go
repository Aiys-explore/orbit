package server

import (
	"testing"
	"time"
)

func TestCompanionUsage(t *testing.T) {
	e := newTestEnv(t)
	post := func(v any) int { code, _ := e.do(t, "POST", "/api/companion/usage", v); return code }
	for _, v := range []string{"null", "[]", "{} {}", "{\"token\":\"secret\"}", "{\"calls\":-1}", "{\"input\":2.2}", "{\"used\":80}", "{\"cost\":-2}"} {
		if post(v) != 400 {
			t.Fatal(v)
		}
	}
	if post(map[string]any{"readAt": time.Now().UnixMilli(), "used": 95}) != 200 || e.srv.Glance.Read(time.Now()).Level != 1 {
		t.Fatal("valid summary")
	}
	if post("{}") != 200 || e.srv.Glance.Read(time.Now()).Level != 0 {
		t.Fatal("disable")
	}
	e.token = ""
	if post("{}") < 400 {
		t.Fatal("unauthenticated")
	}
}
