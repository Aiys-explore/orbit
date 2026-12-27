package hud

import (
	"strings"

	"orbit/internal/model"
)

type sessionSeen struct {
	lastEventAt int64
	lastEvent   string
}

// talkFlight is a cross-agent message direction detected between snapshots.
type talkFlight struct {
	from, to string
}

// queued is current state, including on the first snapshot. Only agents
// and flights are one-shot reactions to changes between snapshots.
type talkCue struct {
	queued  map[string]bool
	agents  []string
	flights []talkFlight
}

// talkTracker spots new messages, session events and cross-agent messages
// between snapshots so the HUD can play short talking bubbles and a message
// dot hopping between the matching Agent icons.
type talkTracker struct {
	ready     bool
	msgs      map[string]string
	sessions  map[string]sessionSeen
	delivered map[string]bool
}

// ingest records the snapshot and returns the agents that should talk and
// the cross-agent hops that should animate now.
func (t *talkTracker) ingest(snap model.Snapshot) talkCue {
	seenMsgs := make(map[string]string, len(snap.Messages))
	seenSessions := make(map[string]sessionSeen, len(snap.Sessions))
	for _, m := range snap.Messages {
		seenMsgs[m.ID] = m.Status
		if m.ID != "" && t.msgs[m.ID] == "delivered" {
			seenMsgs[m.ID] = "delivered"
		}
	}
	for _, s := range snap.Sessions {
		seenSessions[s.Key] = sessionSeen{lastEventAt: s.LastEventAt, lastEvent: s.LastEvent}
	}
	var cue talkCue
	queue := func(agent string) {
		if agent == "" {
			return
		}
		if cue.queued == nil {
			cue.queued = make(map[string]bool)
		}
		cue.queued[agent] = true
	}
	added := make(map[string]bool)
	add := func(agent string) {
		if agent == "" || added[agent] {
			return
		}
		added[agent] = true
		cue.agents = append(cue.agents, agent)
	}
	for _, sess := range snap.Sessions {
		if sess.InboxPending > 0 {
			queue(sess.Agent)
		}
	}
	// Remember confirmations, not queue insertions. Keep a confirmation
	// latched while its thread is in the feed, even across a stale poll.
	delivered := make(map[string]bool)
	carriers := make(map[string]bool)
	observe := func(id, carrier, from, to string, confirmed bool) {
		if carrier != "" {
			carriers[carrier] = true
		}
		if id == "" || delivered[id] || (!confirmed && !t.delivered[id]) {
			return
		}
		delivered[id] = true
		if !t.ready || t.delivered[id] {
			return
		}
		add(from)
		add(to)
		if from != "" && to != "" && from != to {
			cue.flights = append(cue.flights, talkFlight{from: from, to: to})
		}
	}

	// HUDSnapshot returns newest threads first, with replies in append order.
	// A fast round trip can be confirmed entirely between two polls.
	for i := len(snap.AgentMessages) - 1; i >= 0; i-- {
		am := snap.AgentMessages[i]
		observe(am.ID, am.DeliveryMessageID, am.FromAgent, am.ToAgent, am.State == "delivered")
		// Both feeds are capped independently. A thread can outlive its
		// carrier, but a settled carrier must never revive an envelope.
		state := am.State
		if id := am.DeliveryMessageID; id != "" && seenMsgs[id] != "" && (state == "" || state == "queued") {
			state = seenMsgs[id]
		}
		if state == "queued" && !delivered[am.ID] {
			queue(am.ToAgent)
		}
		for _, r := range am.Replies {
			from := r.FromAgent
			if from == "" {
				from = am.ToAgent
			}
			observe(r.ID, r.DeliveryMessageID, from, am.FromAgent, r.AutoDelivered || r.Read)
			// A kept reply alone says nothing about whether it is queued.
			if !delivered[r.ID] && !r.Read && !r.AutoDelivered && !r.AutoPending &&
				r.DeliveryMessageID != "" && seenMsgs[r.DeliveryMessageID] == "queued" {
				queue(am.FromAgent)
			}
		}
	}
	for _, m := range snap.Messages {
		prev, seen := t.msgs[m.ID]
		if carriers[m.ID] || m.ID != "" && prev == "delivered" {
			continue
		}
		if m.Status == "queued" {
			queue(m.Agent)
			continue
		}
		// Direct messages speak on confirmation. Agent carriers wait for
		// their thread, even when the two feeds arrive in different polls.
		if t.ready && m.ID != "" && !strings.HasPrefix(m.From, "agent:") &&
			(m.Status == "delivered" || m.Status == "" && !seen) {
			add(m.Agent)
		}
	}
	if t.ready {
		for _, s := range snap.Sessions {
			prev, ok := t.sessions[s.Key]
			if !ok {
				add(s.Agent)
				continue
			}
			cur := seenSessions[s.Key]
			if cur.lastEventAt != prev.lastEventAt || cur.lastEvent != prev.lastEvent {
				add(s.Agent)
			}
		}
	}

	t.msgs = seenMsgs
	t.sessions = seenSessions
	t.delivered = delivered
	t.ready = true
	return cue
}
