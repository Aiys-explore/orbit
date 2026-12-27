package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"orbit/internal/model"
)

// GetApproval returns a copy of an approval.
func (s *Store) GetApproval(id string) (model.Approval, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.approvals[id]
	if !ok {
		return model.Approval{}, false
	}
	return *a, true
}

// AddApproval adds an externally created approval (for example an ACP request).
func (s *Store) AddApproval(a model.Approval) model.Approval {
	now := s.now().UnixMilli()
	if a.ID == "" {
		a.ID = NewID("apr")
	}
	if a.CreatedAt == 0 {
		a.CreatedAt = now
	}
	if a.Status == "" {
		a.Status = "pending"
	}
	s.mu.Lock()
	cp := a
	s.approvals[a.ID] = &cp
	if a.Resolvable {
		s.waits[a.ID] = make(chan string, 1)
	}
	if sess := s.sessions[a.SessionKey]; sess != nil {
		sess.Status = model.StatusWaitingApproval
		sess.CurrentTool = a.ToolName
		sess.UpdatedAt = now
		sess.LastEventAt = now
		sess.LastEvent = "PermissionRequest"
	}
	s.appendTimelineLocked(a.SessionKey, model.TimelineEvent{
		Kind:   model.TimelineApproval,
		At:     now,
		Label:  toolLabel(a.ToolName),
		Detail: toolPreview(a.ToolInput),
		Ref:    a.ID,
	})
	s.changedLocked()
	s.mu.Unlock()
	// ResolveApproval may already be mutating cp after the unlock.
	return a
}

// ResolveApproval records a decision and wakes any waiting hook or ACP caller.
func (s *Store) ResolveApproval(id, decision, message string) (model.Approval, error) {
	if strings.TrimSpace(decision) == "" {
		return model.Approval{}, errors.New("decision is required")
	}
	s.mu.Lock()
	a, ok := s.approvals[id]
	if !ok {
		s.mu.Unlock()
		return model.Approval{}, errors.New("approval not found")
	}
	if a.Status != "pending" {
		cp := *a
		s.mu.Unlock()
		return cp, fmt.Errorf("approval already %s", cp.Status)
	}
	if !a.Resolvable {
		s.mu.Unlock()
		return model.Approval{}, errors.New("this approval can only be answered in the agent's own UI")
	}
	now := s.now().UnixMilli()
	a.Decision = decision
	a.Message = message
	a.ResolvedAt = now
	if isAllowDecision(*a, decision) {
		a.Status = "allowed"
	} else {
		a.Status = "denied"
	}
	s.appendTimelineLocked(a.SessionKey, model.TimelineEvent{
		Kind:   model.TimelineApprovalDone,
		At:     now,
		Label:  toolLabel(a.ToolName),
		Status: a.Status,
		Ref:    a.ID,
	})
	if ch := s.waits[id]; ch != nil {
		select {
		case ch <- decision:
		default:
		}
	}
	// Keep the wait channel until the waiter consumes it: a fast resolution can
	// land before WaitApproval has looked the channel up.
	if sess := s.sessions[a.SessionKey]; sess != nil {
		if s.hasPendingApprovalLocked(a.SessionKey, id) {
			sess.Status = model.StatusWaitingApproval
		} else {
			sess.Status = model.StatusWorking
		}
		sess.UpdatedAt = now
	}
	cp := *a
	delete(s.approvals, id)
	s.changedLocked()
	s.mu.Unlock()
	return cp, nil
}

func (s *Store) hasPendingApprovalLocked(sessionKey, skipID string) bool {
	for id, a := range s.approvals {
		if id == skipID {
			continue
		}
		if a.SessionKey == sessionKey && a.Status == "pending" {
			return true
		}
	}
	return false
}

func isAllowDecision(a model.Approval, decision string) bool {
	if decision == "allow" || decision == "allow_once" || decision == "allow_always" {
		return true
	}
	for _, opt := range a.Options {
		if opt.ID == decision {
			return strings.HasPrefix(opt.Kind, "allow") || strings.HasPrefix(strings.ToLower(opt.ID), "allow")
		}
	}
	return strings.HasPrefix(strings.ToLower(decision), "allow")
}

// WaitApproval blocks until the approval is resolved, the context ends, or timeout.
func (s *Store) WaitApproval(ctx context.Context, id string, timeout time.Duration) (string, bool) {
	s.mu.Lock()
	ch := s.waits[id]
	s.mu.Unlock()
	if ch == nil {
		return "", false
	}
	var timer <-chan time.Time
	if timeout > 0 {
		t := time.NewTimer(timeout)
		defer t.Stop()
		timer = t.C
	}
	select {
	case d := <-ch:
		s.mu.Lock()
		delete(s.waits, id)
		s.mu.Unlock()
		return d, true
	case <-ctx.Done():
		s.expirePending(id, "cancelled")
		return "", false
	case <-timer:
		s.expirePending(id, "expired")
		return "", false
	}
}

func (s *Store) expirePending(id, status string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.waits, id)
	a, ok := s.approvals[id]
	if !ok || a.Status != "pending" {
		return
	}
	a.Status = status
	a.ResolvedAt = s.now().UnixMilli()
	s.appendTimelineLocked(a.SessionKey, model.TimelineEvent{
		Kind:   model.TimelineApprovalDone,
		At:     a.ResolvedAt,
		Label:  toolLabel(a.ToolName),
		Status: status,
		Ref:    a.ID,
	})
	if sess := s.sessions[a.SessionKey]; sess != nil && sess.Status == model.StatusWaitingApproval {
		if s.hasPendingApprovalLocked(a.SessionKey, id) {
			sess.Status = model.StatusWaitingApproval
		} else {
			sess.Status = model.StatusWorking
		}
	}
	delete(s.approvals, id)
	s.changedLocked()
}

// CancelApprovalsForSession cancels pending approvals belonging to a session.
func (s *Store) CancelApprovalsForSession(sessionKey, status string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now().UnixMilli()
	changed := false
	for id, a := range s.approvals {
		if a.SessionKey != sessionKey || a.Status != "pending" {
			continue
		}
		a.Status = status
		a.ResolvedAt = now
		s.appendTimelineLocked(a.SessionKey, model.TimelineEvent{
			Kind:   model.TimelineApprovalDone,
			At:     now,
			Label:  toolLabel(a.ToolName),
			Status: status,
			Ref:    a.ID,
		})
		if ch := s.waits[id]; ch != nil {
			select {
			case ch <- "deny":
			default:
			}
		}
		delete(s.approvals, id)
		changed = true
	}
	if changed {
		s.changedLocked()
	}
}
