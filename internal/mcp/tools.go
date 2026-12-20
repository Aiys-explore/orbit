package mcp

// Tools returns the three cross-agent tools Orbit exposes through MCP.
func Tools() []map[string]any {
	return []map[string]any{
		{
			"name":        "list_sessions",
			"description": "列出 Orbit 看到的本机其他 Agent 会话（最近 24 小时活跃的主会话，以及你自己的会话），用于跨 Agent 发消息前选收件人。每行包含：id（发送时用作 to）、client（codex、zcode、minimax-code、claude、deepseek）、title、project（工作目录）、state（idle / running / waitingForApproval）、model、reachable（现在是否可投递：true 可投递，false 不可投递并附 reason，null 表示要等下一回合结束并附 reason）、steerable（当前是否支持插入进行中的回合，Orbit 暂不支持，恒为 false）、self（是否就是你自己）。无入参。",
			"inputSchema": map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			"annotations": map[string]any{"readOnlyHint": true},
		},
		{
			"name":        "send_message",
			"description": "给本机另一个 Agent 会话发送消息（收件人 id 来自 list_sessions）。返回 JSON：id（本次消息 id）、to、delivered（是否已交给投递队列）、state、expectReply、reason。消息以带发送方标识的正文投递：首行 [Orbit · 来自 <客户端> · <消息 id> · 会话 <会话 id>]，末行请对方完成后用 Orbit 的 send_message 并带上 reply_to: <消息 id> 回复（不带 reply_to 发出的新消息默认要求回复）。对方的回复会自动记录到这条消息下，并尽量投递回你的会话（Codex 在当前回合结束时或空闲时以新回合收到，ACP 会话立即收到，其他 hooks 会话在回合结束时收到）；同时你始终可以用 get_replies(id=<消息 id>, wait=最多 20 秒) 读取。回复你收到的一条消息时传 reply_to=<收到的消息 id>，可省略 to（默认回到原发送方）；回复默认不再要求对方回覆，除非 require_reply=true。不要发给自己；不要给同一个收件人重复发送同一条消息。Orbit 暂不支持 steer、按消息切换模型（model）或撤回未投递消息（replaces）。",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"to": map[string]any{
						"type":        "string",
						"description": "收件人会话的 id（来自 list_sessions）；带 reply_to 时可省略，默认回复给原发送方。",
					},
					"text": map[string]any{
						"type":        "string",
						"description": "要发送的完整正文。",
					},
					"delivery": map[string]any{
						"type":        "string",
						"description": "兼容旧调用：只接受 queue（默认，排队投递）；steer 会被拒绝，Orbit 暂不支持插入进行中的回合。",
					},
					"reply_to": map[string]any{
						"type":        "string",
						"description": "你收到的一条消息的 id；填写后本条作为对该消息的回复，默认回到原发送方。",
					},
					"require_reply": map[string]any{
						"type":        "boolean",
						"description": "仅与 reply_to 一起使用：true 表示你还需要对方回复本条，会附上要求回复的末行。不带 reply_to 的消息默认就要求回复。",
					},
				},
				"required":             []any{"text"},
				"additionalProperties": false,
			},
			"annotations": map[string]any{"readOnlyHint": false},
		},
		{
			"name":        "get_replies",
			"description": "读取你通过 send_message 发出并要求回复（不带 reply_to，或带 reply_to 且 require_reply=true）的消息的回复。回复到达后保留 1 小时。带 id 只查那一条；不带 id 列出仍有回复保留、或 24 小时内发出且还没有回复的消息。每条包含 id、to（收件人）、sentAtMs、state：waiting（还没有回复，稍后再查，不要重复发送原消息）、replied（replies 列出本次新回复：id、from、text、sentAtMs；readBefore 是之前已经给过或已自动投递的条数）、read（回复之前已经给过你或已自动投递回你的会话，不要重复处理）、expired（回复到达后超过 1 小时已过期）、refused（消息未投递，reason 说明原因）、notKept（这条消息没有要求回复）。每个回复默认只返回一次，again:true 可重取已给过的（1 小时内）；已自动投递的回复仍返回 read，不会以 replied 返回。wait 指定还没有新回复时最多等待多少秒（0-20）。",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"id": map[string]any{
						"type":        "string",
						"description": "send_message 返回的消息 id；不填则列出所有相关消息。",
					},
					"wait": map[string]any{
						"type":        "integer",
						"minimum":     0,
						"maximum":     20,
						"description": "还没有新回复时最多等待的秒数，0 表示不等待。",
					},
					"again": map[string]any{
						"type":        "boolean",
						"description": "true 表示把之前已经给过你的回复也重新返回（1 小时内）；已自动投递的回复仍为 read，不会以 replied 返回。",
					},
				},
				"additionalProperties": false,
			},
			"annotations": map[string]any{"readOnlyHint": true},
		},
	}
}
