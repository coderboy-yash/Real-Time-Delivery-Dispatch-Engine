package demoapi

import "sync"

// Hub fans live messages out to every connected browser.
//
// Each browser keeps only the LATEST message of each type. If a browser is
// slow (busy tab, slow laptop), older snapshots are replaced, never queued —
// so one slow browser can't make the server buffer without limit, and it
// always catches up to the current state. The same idea as coalescing rider
// updates in the location service.
type Hub struct {
	mu   sync.Mutex
	subs map[*subscription]struct{}
}

// NewHub returns an empty hub.
func NewHub() *Hub { return &Hub{subs: make(map[*subscription]struct{})} }

type subscription struct {
	mu      sync.Mutex
	pending map[string]Message // type -> latest message not yet sent
	notify  chan struct{}      // capacity 1: "there is something pending"
}

// Publish delivers msg to all subscribers, replacing any unsent message of
// the same type. It never blocks.
func (h *Hub) Publish(msg Message) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.subs {
		s.mu.Lock()
		s.pending[msg.Type] = msg
		s.mu.Unlock()
		select {
		case s.notify <- struct{}{}:
		default: // already notified
		}
	}
}

// Subscribe registers a subscriber. Call the returned func to leave.
func (h *Hub) Subscribe() (*subscription, func()) {
	s := &subscription{pending: make(map[string]Message), notify: make(chan struct{}, 1)}
	h.mu.Lock()
	h.subs[s] = struct{}{}
	h.mu.Unlock()
	return s, func() {
		h.mu.Lock()
		delete(h.subs, s)
		h.mu.Unlock()
	}
}

// Subscribers returns the number of connected browsers.
func (h *Hub) Subscribers() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs)
}

// take returns and clears everything pending.
func (s *subscription) take() []Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Message, 0, len(s.pending))
	for _, m := range s.pending {
		out = append(out, m)
	}
	clear(s.pending)
	return out
}
