package acp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
	"sync"
)

// RPCError is a JSON-RPC error object.
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func (e *RPCError) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

type requestHandler func(method string, params json.RawMessage) (any, *RPCError)
type notificationHandler func(method string, params json.RawMessage)

// Conn is a newline-delimited JSON-RPC 2.0 connection over stdio.
type Conn struct {
	w         io.Writer
	writeMu   sync.Mutex
	mu        sync.Mutex
	pending   map[string]chan rpcMessage
	nextID    int64
	reqHandle requestHandler
	notifFn   notificationHandler
	done      chan struct{}
	closeOnce sync.Once
	closeErr  error
	onClose   func(error)
}

// NewConn builds a JSON-RPC connection.
func NewConn(w io.Writer, req requestHandler, notif notificationHandler) *Conn {
	return &Conn{
		w:         w,
		pending:   map[string]chan rpcMessage{},
		reqHandle: req,
		notifFn:   notif,
		done:      make(chan struct{}),
	}
}

// Done is closed when the connection ends.
func (c *Conn) Done() <-chan struct{} { return c.done }

// SetOnClose sets a callback invoked when the read loop ends.
func (c *Conn) SetOnClose(fn func(error)) { c.onClose = fn }

// Start begins reading messages from r.
func (c *Conn) Start(r io.Reader) {
	go c.readLoop(r)
}

func (c *Conn) readLoop(r io.Reader) {
	reader := bufio.NewReaderSize(r, 64*1024)
	for {
		line, err := reader.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			c.handleLine(bytes.TrimSpace(line))
		}
		if err != nil {
			c.Close(err)
			return
		}
	}
}

func (c *Conn) handleLine(line []byte) {
	var msg rpcMessage
	if err := json.Unmarshal(line, &msg); err != nil {
		return
	}
	if msg.Method != "" {
		if len(msg.ID) > 0 && string(msg.ID) != "null" {
			go c.handleRequest(msg)
			return
		}
		if c.notifFn != nil {
			// Notifications are handled inline so their state updates stay in
			// wire order with the response that follows them.
			c.notifFn(msg.Method, msg.Params)
		}
		return
	}
	key := idKey(msg.ID)
	c.mu.Lock()
	ch := c.pending[key]
	delete(c.pending, key)
	c.mu.Unlock()
	if ch != nil {
		ch <- msg
	}
}

func (c *Conn) handleRequest(msg rpcMessage) {
	var result any
	var rpcErr *RPCError
	if c.reqHandle == nil {
		rpcErr = &RPCError{Code: -32601, Message: "Method not found"}
	} else {
		result, rpcErr = c.reqHandle(msg.Method, msg.Params)
	}
	resp := map[string]any{"jsonrpc": "2.0", "id": msg.ID}
	if rpcErr != nil {
		resp["error"] = rpcErr
	} else {
		if result == nil {
			result = map[string]any{}
		}
		resp["result"] = result
	}
	_ = c.writeJSON(resp)
}

func idKey(id json.RawMessage) string {
	s := strings.TrimSpace(string(id))
	if strings.HasPrefix(s, "\"") {
		return s
	}
	var n json.Number
	if json.Unmarshal(id, &n) == nil {
		return n.String()
	}
	return s
}

func (c *Conn) writeJSON(v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err = c.w.Write(data)
	return err
}

// Request sends a JSON-RPC request and waits for its response.
func (c *Conn) Request(ctx context.Context, method string, params any) (json.RawMessage, error) {
	raw, _, err := c.RequestWithWriteStatus(ctx, method, params)
	return raw, err
}

// RequestWithWriteStatus is like Request but also reports whether the request
// payload was successfully written to the transport. Callers use written to
// distinguish "never sent" from "sent, outcome unknown" when the connection
// closes or the context is canceled.
func (c *Conn) RequestWithWriteStatus(ctx context.Context, method string, params any) (json.RawMessage, bool, error) {
	c.mu.Lock()
	c.nextID++
	id := c.nextID
	key := strconv.FormatInt(id, 10)
	ch := make(chan rpcMessage, 1)
	select {
	case <-c.done:
		c.mu.Unlock()
		return nil, false, errors.New("ACP connection closed")
	default:
	}
	c.pending[key] = ch
	c.mu.Unlock()

	payload := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		payload["params"] = params
	}
	if err := c.writeJSON(payload); err != nil {
		c.removePending(key)
		return nil, false, err
	}
	select {
	case msg := <-ch:
		if msg.Error != nil {
			return nil, true, msg.Error
		}
		return msg.Result, true, nil
	case <-ctx.Done():
		c.removePending(key)
		return nil, true, ctx.Err()
	case <-c.done:
		if c.closeErr != nil {
			return nil, true, c.closeErr
		}
		return nil, true, errors.New("ACP connection closed")
	}
}

func (c *Conn) removePending(key string) {
	c.mu.Lock()
	delete(c.pending, key)
	c.mu.Unlock()
}

// Notify sends a JSON-RPC notification.
func (c *Conn) Notify(method string, params any) error {
	payload := map[string]any{"jsonrpc": "2.0", "method": method}
	if params != nil {
		payload["params"] = params
	}
	return c.writeJSON(payload)
}

// Close ends the connection once.
func (c *Conn) Close(err error) {
	c.closeOnce.Do(func() {
		c.closeErr = err
		close(c.done)
		if c.onClose != nil {
			c.onClose(err)
		}
	})
}
