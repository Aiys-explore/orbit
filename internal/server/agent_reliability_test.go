package server

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"orbit/internal/model"
	"orbit/internal/store"
)

func TestSendMessageIdempotencyKeyReturnsOriginal(t *testing.T) {
	e := newTestEnv(t)
	installAgentHooks(t, e, "codex", "zcode")
	hookCallWithChain(t, e, "codex", `{"hook_event_name":"UserPromptSubmit","session_id":"c1","prompt":"codex"}`, "500")
	hookCallWithChain(t, e, "zcode", `{"hook_event_name":"UserPromptSubmit","session_id":"z1","prompt":"zcode"}`, "700")
	caller := map[string]any{"client": "codex", "metaSessionId": "c1"}

	code, first := callAgentTool(t, e, "send_message", caller, map[string]any{
		"to": "zcode:z1", "text": "同一条", "idempotency_key": "retry-1",
	})
	if code != 200 || first["delivered"] != true {
		t.Fatalf("first send = %d %+v", code, first)
	}
	code, second := callAgentTool(t, e, "send_message", caller, map[string]any{
		"to": "z1", "text": "同一条（重试）", "idempotency_key": "retry-1",
	})
	if code != 200 || second["id"] != first["id"] || second["idempotent"] != true {
		t.Fatalf("retry send = %d %+v, first=%+v", code, second, first)
	}
	if n := len(e.state(t).Messages); n != 1 {
		t.Fatalf("queued messages = %d, want 1", n)
	}

	code, bad := callAgentTool(t, e, "send_message", caller, map[string]any{
		"to": "z1", "text": "x", "idempotency_key": "bad key",
	})
	if code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(bad["error"]), "idempotency_key") {
		t.Fatalf("invalid key = %d %+v", code, bad)
	}
}

func TestSendMessageHopAndBurstLoopProtection(t *testing.T) {
	e := newTestEnv(t)
	installAgentHooks(t, e, "codex", "zcode")
	hookCallWithChain(t, e, "codex", `{"hook_event_name":"UserPromptSubmit","session_id":"c1","prompt":"codex"}`, "500")
	hookCallWithChain(t, e, "zcode", `{"hook_event_name":"UserPromptSubmit","session_id":"z1","prompt":"zcode"}`, "700")
	codexCaller := map[string]any{"client": "codex", "metaSessionId": "c1"}
	zcodeCaller := map[string]any{"client": "zcode", "ancestors": []int{700}}

	_, out := callAgentTool(t, e, "send_message", codexCaller, map[string]any{"to": "z1", "text": "hop-1"})
	if out["delivered"] != true {
		t.Fatalf("initial send = %+v", out)
	}
	parent := out["id"].(string)
	for hop := 2; hop <= agentMaxHop; hop++ {
		var caller map[string]any
		if hop%2 == 0 {
			caller = zcodeCaller
		} else {
			caller = codexCaller
		}
		_, out = callAgentTool(t, e, "send_message", caller, map[string]any{
			"reply_to": parent, "text": fmt.Sprintf("hop-%d", hop), "require_reply": true,
		})
		if out["delivered"] != true {
			t.Fatalf("hop %d send = %+v", hop, out)
		}
		parent = out["id"].(string)
	}
	_, out = callAgentTool(t, e, "send_message", codexCaller, map[string]any{
		"reply_to": parent, "text": "too far", "require_reply": true,
	})
	if out["delivered"] != false || !strings.Contains(fmt.Sprint(out["reason"]), "跳数") {
		t.Fatalf("hop limit = %+v", out)
	}

	e2 := newTestEnv(t)
	installAgentHooks(t, e2, "codex", "zcode")
	hookCallWithChain(t, e2, "codex", `{"hook_event_name":"UserPromptSubmit","session_id":"c2","prompt":"codex"}`, "500")
	hookCallWithChain(t, e2, "zcode", `{"hook_event_name":"UserPromptSubmit","session_id":"z2","prompt":"zcode"}`, "700")
	c2 := map[string]any{"client": "codex", "metaSessionId": "c2"}
	for i := 0; i < agentPairBurstLimit; i++ {
		_, sent := callAgentTool(t, e2, "send_message", c2, map[string]any{"to": "z2", "text": fmt.Sprintf("burst-%d", i)})
		if sent["delivered"] != true {
			t.Fatalf("burst send %d = %+v", i, sent)
		}
	}
	_, blocked := callAgentTool(t, e2, "send_message", c2, map[string]any{"to": "z2", "text": "burst-overflow"})
	if blocked["delivered"] != false || !strings.Contains(fmt.Sprint(blocked["reason"]), "循环") {
		t.Fatalf("burst limit = %+v", blocked)
	}
}

func TestQueuedAgentMessageTTLExpiresBeforeDelivery(t *testing.T) {
	e := newTestEnv(t)
	installAgentHooks(t, e, "zcode")
	hookCallWithChain(t, e, "zcode", `{"hook_event_name":"UserPromptSubmit","session_id":"z-ttl","prompt":"zcode"}`, "700")
	old := time.Now().Add(-2 * time.Hour).UnixMilli()
	e.st.AddAgentMessage(model.AgentMessage{
		ID: "am-ttl", FromKey: "codex:c1", FromAgent: "codex", FromSessionID: "c1",
		ToKey: "zcode:z-ttl", ToAgent: "zcode", ToSessionID: "z-ttl",
		Text: "stale", Asked: true, State: "queued", DeliveryMessageID: "dm-ttl", SentAtMs: old,
	})
	e.st.AddMessage(model.Message{
		ID: "dm-ttl", Agent: "zcode", SessionKey: "zcode:z-ttl", SessionID: "z-ttl",
		From: "agent:codex", Text: "stale delivery", Status: "queued", Delivery: "agent:codex", CreatedAt: old,
	})

	_, stopBody := hookCallWithChain(t, e, "zcode", `{"hook_event_name":"Stop","session_id":"z-ttl"}`, "700")
	if strings.TrimSpace(stopBody) != "{}" {
		t.Fatalf("expired message was injected: %s", stopBody)
	}
	if got := e.st.DeliveryStatus("dm-ttl"); got != "failed" {
		t.Fatalf("expired delivery status = %q, want failed", got)
	}
	msg, ok := e.st.GetAgentMessage("am-ttl")
	if !ok || msg.State != "failed" || !strings.Contains(msg.Reason, "过期") {
		t.Fatalf("expired agent message = %+v ok=%v", msg, ok)
	}
}

func TestListSessionsQualifiedIDAndDeadProcess(t *testing.T) {
	e := newTestEnv(t)
	installAgentHooks(t, e, "codex", "zcode")
	hookCallWithChain(t, e, "codex", `{"hook_event_name":"UserPromptSubmit","session_id":"c-live","prompt":"codex"}`, "500")
	hookCallWithChain(t, e, "zcode", `{"hook_event_name":"UserPromptSubmit","session_id":"z-dead","prompt":"zcode"}`, "700")
	e.srv.pidAlive = func(pid int) bool { return pid == 500 }

	_, out := callAgentTool(t, e, "list_sessions", map[string]any{"client": "codex", "metaSessionId": "c-live"}, map[string]any{})
	var sawDead bool
	for _, r := range out["sessions"].([]any) {
		row := r.(map[string]any)
		if row["sessionId"] == "z-dead" {
			sawDead = true
			if row["id"] != "zcode:z-dead" || row["live"] != false || row["reachable"] != false {
				t.Fatalf("dead zcode row = %+v", row)
			}
			if !strings.Contains(fmt.Sprint(row["reason"]), "退出") {
				t.Fatalf("dead reason = %v", row["reason"])
			}
		}
		if row["sessionId"] == "c-live" && (row["id"] != "codex:c-live" || row["live"] != true) {
			t.Fatalf("live codex row = %+v", row)
		}
	}
	if !sawDead {
		t.Fatalf("dead session missing: %+v", out)
	}

	caller := map[string]any{"client": "codex", "metaSessionId": "c-live"}
	_, refused := callAgentTool(t, e, "send_message", caller, map[string]any{"to": "zcode:z-dead", "text": "hi"})
	if refused["delivered"] != false || !strings.Contains(fmt.Sprint(refused["reason"]), "退出") {
		t.Fatalf("send to dead session = %+v", refused)
	}

	_, sent := callAgentTool(t, e, "send_message", caller, map[string]any{"to": "codex:c-live", "text": "self"})
	if sent["delivered"] != false || !strings.Contains(fmt.Sprint(sent["reason"]), "自己") {
		t.Fatalf("qualified self send = %+v", sent)
	}
}

func TestGetRepliesCursorReplay(t *testing.T) {
	e := newTestEnv(t)
	installAgentHooks(t, e, "codex", "zcode")
	hookCallWithChain(t, e, "codex", `{"hook_event_name":"UserPromptSubmit","session_id":"c1","prompt":"codex"}`, "500")
	hookCallWithChain(t, e, "zcode", `{"hook_event_name":"UserPromptSubmit","session_id":"z-cur","prompt":"zcode"}`, "810")
	hookCallWithChain(t, e, "zcode", `{"hook_event_name":"Stop","session_id":"z-cur"}`, "810")
	codexCaller := map[string]any{"client": "codex", "metaSessionId": "c1"}
	zcodeCaller := map[string]any{"client": "zcode", "ancestors": []int{810}}

	_, out := callAgentTool(t, e, "send_message", zcodeCaller, map[string]any{"to": "c1", "text": "cursor?"})
	msgID := out["id"].(string)
	hookCallWithChain(t, e, "codex", `{"hook_event_name":"Stop","session_id":"c1"}`, "500")
	_, reply := callAgentTool(t, e, "send_message", codexCaller, map[string]any{"reply_to": msgID, "text": "cursor-reply"})
	replyID := reply["id"].(string)

	_, first := callAgentTool(t, e, "get_replies", zcodeCaller, map[string]any{"id": msgID, "cursor": ""})
	row := first["messages"].([]any)[0].(map[string]any)
	if row["state"] != "replied" || first["cursor"] != replyID {
		t.Fatalf("cursor first read = %+v", first)
	}
	_, replay := callAgentTool(t, e, "get_replies", zcodeCaller, map[string]any{"id": msgID, "cursor": ""})
	row = replay["messages"].([]any)[0].(map[string]any)
	if row["state"] != "replied" || replay["cursor"] != replyID {
		t.Fatalf("cursor replay = %+v", replay)
	}
	if row["replies"].([]any)[0].(map[string]any)["text"] != "cursor-reply" {
		t.Fatalf("cursor replay replies = %+v", row)
	}

	_, advanced := callAgentTool(t, e, "get_replies", zcodeCaller, map[string]any{"id": msgID, "cursor": replyID})
	row = advanced["messages"].([]any)[0].(map[string]any)
	if row["state"] == "replied" {
		t.Fatalf("advanced cursor still returned replies: %+v", advanced)
	}

	_, legacy := callAgentTool(t, e, "get_replies", zcodeCaller, map[string]any{"id": msgID})
	row = legacy["messages"].([]any)[0].(map[string]any)
	if row["state"] != "read" {
		t.Fatalf("legacy consume-once after cursor reads = %+v", legacy)
	}
}

func TestRunTaskIdempotencyAttributionAndCancel(t *testing.T) {
	e := newTestEnv(t)
	installAgentHooks(t, e, "codex")
	hookCallWithChain(t, e, "codex", `{"hook_event_name":"UserPromptSubmit","session_id":"c-task","prompt":"codex"}`, "500")
	cwd := t.TempDir()
	started := make(chan struct{})
	var calls atomic.Int32
	e.srv.tasks.mu.Lock()
	e.srv.tasks.runner = funcTaskRunner(func(ctx context.Context, req taskRequest) (taskOutcome, error) {
		calls.Add(1)
		close(started)
		<-ctx.Done()
		return taskOutcome{}, ctx.Err()
	})
	e.srv.tasks.mu.Unlock()

	caller := map[string]any{"client": "codex", "metaSessionId": "c-task"}
	code, first := callAgentTool(t, e, "run_task", caller, map[string]any{
		"agent": "codex", "prompt": "取消我", "cwd": cwd, "wait": 0, "idempotency_key": "task-retry",
	})
	if code != 200 {
		t.Fatalf("run_task = %d %+v", code, first)
	}
	id, _ := first["id"].(string)
	if id == "" || first["callerKey"] != "codex:c-task" || first["callerClient"] != "codex" {
		t.Fatalf("attribution = %+v", first)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("runner did not start")
	}

	_, retry := callAgentTool(t, e, "run_task", caller, map[string]any{
		"agent": "codex", "prompt": "取消我-重试", "cwd": cwd, "wait": 0, "idempotency_key": "task-retry",
	})
	if retry["id"] != id {
		t.Fatalf("idempotent run_task = %+v, first=%+v", retry, first)
	}
	if calls.Load() != 1 {
		t.Fatalf("runner calls = %d, want 1", calls.Load())
	}

	code, cancelled := callAgentTool(t, e, "cancel_task", caller, map[string]any{"id": id})
	if code != 200 || cancelled["state"] != taskStateCancelled {
		t.Fatalf("cancel_task = %d %+v", code, cancelled)
	}
	if !strings.Contains(fmt.Sprint(cancelled["error"]), "取消") {
		t.Fatalf("cancel error = %+v", cancelled)
	}
	_, got := callAgentTool(t, e, "get_task", caller, map[string]any{"id": id, "wait": 0})
	if got["state"] != taskStateCancelled {
		t.Fatalf("get_task after cancel = %+v", got)
	}

	code, missing := callAgentTool(t, e, "cancel_task", caller, map[string]any{})
	if code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(missing["error"]), "id 必填") {
		t.Fatalf("cancel missing id = %d %+v", code, missing)
	}
}

func TestStoreIdempotencyLookupWindow(t *testing.T) {
	st := store.New("")
	st.AddAgentMessage(model.AgentMessage{
		ID: "am-old", FromKey: "codex:c1", IdempotencyKey: "k1", SentAtMs: 1000, Text: "old",
	})
	if _, ok := st.AgentMessageByIdempotency("codex:c1", "k1", 1000+store.AgentIdempotencyWindowMs+1, store.AgentIdempotencyWindowMs); ok {
		t.Fatal("expired idempotency key still matched")
	}
	st.AddAgentMessage(model.AgentMessage{
		ID: "am-new", FromKey: "codex:c1", IdempotencyKey: "k1", SentAtMs: 5000, Text: "new",
	})
	got, ok := st.AgentMessageByIdempotency("codex:c1", "k1", 5000, store.AgentIdempotencyWindowMs)
	if !ok || got.ID != "am-new" {
		t.Fatalf("lookup = %+v ok=%v", got, ok)
	}
}
