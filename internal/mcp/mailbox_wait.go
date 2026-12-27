package mcp

import (
	"bufio"
	"context"
	"encoding/json"
)

const maxMailboxWaits = 16

type inputLine struct {
	data []byte
	err  error
}

// Only the Run loop touches pairing state, tracks requests and writes stdout.
// Keep at most one more input line in flight while it handles a response.
func readMailboxLines(reader *bufio.Reader, stop <-chan struct{}) <-chan inputLine {
	lines := make(chan inputLine)
	go func() {
		for {
			data, err := reader.ReadBytes('\n')
			select {
			case lines <- inputLine{data, err}:
			case <-stop:
				return
			}
			if err != nil {
				return
			}
		}
	}()
	return lines
}

type waitResponse struct {
	key  string
	data []byte
}

// Preserve numeric IDs without a float64 round trip. Decode equivalent JSON
// string escapes to the same key, distinct from the corresponding number.
func requestKey(id json.RawMessage) string {
	if len(id) != 0 {
		switch {
		case id[0] == '"':
			var text string
			if json.Unmarshal(id, &text) == nil {
				return "s" + text
			}
		case id[0] == '-' || (id[0] >= '0' && id[0] <= '9'):
			return string(id)
		}
	}
	return ""
}

func (s *stdioServer) startWait(id json.RawMessage, name string, args map[string]any, caller callerPayload) *rpcError {
	key := requestKey(id)
	if key == "" {
		return &rpcError{Code: -32600, Message: "Invalid request ID"}
	}
	if len(s.pending) >= maxMailboxWaits {
		return &rpcError{Code: -32000, Message: "此连接等待中的请求已达上限，请稍后重试。"}
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.pending[key] = cancel
	go func() {
		result := s.forwardTool(ctx, name, args, caller)
		s.completed <- waitResponse{key, marshalResponse(id, result, nil)}
	}()
	return nil
}

func (s *stdioServer) cancelWait(params json.RawMessage) {
	var p struct {
		RequestID json.RawMessage `json:"requestId"`
	}
	if json.Unmarshal(params, &p) != nil {
		return
	}
	key := requestKey(p.RequestID)
	if cancel := s.pending[key]; cancel != nil {
		cancel()
		// Keep the slot until the HTTP call exits, but discard its response.
		s.pending[key] = nil
	}
}

func (s *stdioServer) finishWait(done waitResponse) []byte {
	cancel := s.pending[done.key]
	delete(s.pending, done.key)
	if cancel == nil {
		return nil
	}
	cancel()
	return done.data
}

func (s *stdioServer) stopWaits() {
	for _, cancel := range s.pending {
		if cancel != nil {
			cancel()
		}
	}
	for range len(s.pending) {
		<-s.completed
	}
}
