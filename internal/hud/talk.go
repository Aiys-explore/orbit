package hud

import "orbit/internal/model"

type sessionSeen struct {
	lastEventAt int64
	lastEvent   string
}

// talkTracker spots new messages and session events between snapshots so the
// HUD can play a short talking animation for the matching agent bot.
type talkTracker struct {
	ready    bool
	msgs     map[string]bool
	sessions map[string]sessionSeen
}

// ingest records the snapshot and returns the agents that should talk now.
func (t *talkTracker) ingest(snap model.Snapshot) []string {
	seenMsgs := make(map[string]bool, len(snap.Messages))
	seenSessions := make(map[string]sessionSeen, len(snap.Sessions))
	for _, m := range snap.Messages {
		seenMsgs[m.ID] = true
	}
	for _, s := range snap.Sessions {
		seenSessions[s.Key] = sessionSeen{lastEventAt: s.LastEventAt, lastEvent: s.LastEvent}
	}

	var agents []string
	added := make(map[string]bool)
	add := func(agent string) {
		if agent == "" || added[agent] {
			return
		}
		added[agent] = true
		agents = append(agents, agent)
	}

	if t.ready {
		for _, m := range snap.Messages {
			if !t.msgs[m.ID] {
				add(m.Agent)
			}
		}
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
	t.ready = true
	return agents
}
