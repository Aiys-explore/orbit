package hud

import "orbit/internal/model"

type sessionSeen struct {
	lastEventAt int64
	lastEvent   string
}

// talkFlight is a cross-agent message direction detected between snapshots.
type talkFlight struct {
	from, to string
}

// talkCue gathers the agents that should show a speech bubble and the
// cross-agent message hops detected between two snapshots.
type talkCue struct {
	agents  []string
	flights []talkFlight
}

// talkTracker spots new messages, session events and cross-agent messages
// between snapshots so the HUD can play short talking bubbles and a message
// dot hopping between the matching Agent icons.
type talkTracker struct {
	ready     bool
	msgs      map[string]bool
	sessions  map[string]sessionSeen
	agentMsgs map[string]bool
}

// ingest records the snapshot and returns the agents that should talk and
// the cross-agent hops that should animate now.
func (t *talkTracker) ingest(snap model.Snapshot) talkCue {
	seenMsgs := make(map[string]bool, len(snap.Messages))
	seenSessions := make(map[string]sessionSeen, len(snap.Sessions))
	for _, m := range snap.Messages {
		seenMsgs[m.ID] = true
	}
	for _, s := range snap.Sessions {
		seenSessions[s.Key] = sessionSeen{lastEventAt: s.LastEventAt, lastEvent: s.LastEvent}
	}
	seenAgent := make(map[string]bool)
	for _, am := range snap.AgentMessages {
		seenAgent[am.ID] = true
		for _, r := range am.Replies {
			seenAgent[r.ID] = true
		}
	}

	var cue talkCue
	added := make(map[string]bool)
	add := func(agent string) {
		if agent == "" || added[agent] {
			return
		}
		added[agent] = true
		cue.agents = append(cue.agents, agent)
	}
	addFlight := func(from, to string) {
		add(from)
		add(to)
		if from != "" && to != "" && from != to {
			cue.flights = append(cue.flights, talkFlight{from: from, to: to})
		}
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
		// Cross-agent threads: a new root flies from sender to receiver; a
		// new reply flies back from the replier to the root's sender.
		for _, am := range snap.AgentMessages {
			rootNew := !t.agentMsgs[am.ID]
			if rootNew {
				addFlight(am.FromAgent, am.ToAgent)
			}
			for _, r := range am.Replies {
				if rootNew || t.agentMsgs[r.ID] {
					continue
				}
				from := r.FromAgent
				if from == "" {
					from = am.ToAgent
				}
				addFlight(from, am.FromAgent)
			}
		}
	}

	t.msgs = seenMsgs
	t.sessions = seenSessions
	t.agentMsgs = seenAgent
	t.ready = true
	return cue
}
