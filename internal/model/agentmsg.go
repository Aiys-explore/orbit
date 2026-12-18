package model

// AgentMessage is one message sent between agent sessions through Orbit's
// MCP tools. Replies are AgentMessages too, linked by ReplyTo.
type AgentMessage struct {
	ID                string       `json:"id"`
	FromKey           string       `json:"fromKey"`
	FromAgent         string       `json:"fromAgent"`
	FromSessionID     string       `json:"fromSessionId"`
	FromTitle         string       `json:"fromTitle,omitempty"`
	ToKey             string       `json:"toKey"`
	ToAgent           string       `json:"toAgent"`
	ToSessionID       string       `json:"toSessionId"`
	ToTitle           string       `json:"toTitle,omitempty"`
	Text              string       `json:"text"`
	SentAtMs          int64        `json:"sentAtMs"`
	ReplyTo           string       `json:"replyTo,omitempty"`
	Asked             bool         `json:"asked,omitempty"`
	Replied           bool         `json:"replied,omitempty"`
	State             string       `json:"state,omitempty"` // queued | delivering | delivered | failed | cancelled
	Reason            string       `json:"reason,omitempty"`
	DeliveryMessageID string       `json:"deliveryMessageId,omitempty"`
	Replies           []AgentReply `json:"replies,omitempty"`
}

// AgentReply is one kept reply attached to the message it answers.
type AgentReply struct {
	ID                string `json:"id"`
	MessageID         string `json:"messageId"`
	FromKey           string `json:"fromKey"`
	FromAgent         string `json:"fromAgent"`
	FromSessionID     string `json:"fromSessionId"`
	FromTitle         string `json:"fromTitle,omitempty"`
	Text              string `json:"text"`
	SentAtMs          int64  `json:"sentAtMs"`
	Read              bool   `json:"read,omitempty"`
	AutoDelivered     bool   `json:"autoDelivered,omitempty"`
	AutoPending       bool   `json:"autoPending,omitempty"`
	DeliveryMessageID string `json:"deliveryMessageId,omitempty"`
}
