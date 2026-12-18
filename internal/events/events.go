// Package events fans out what happens (frames changed, an agent's run
// progressing, the dev server's state) to the UI's event streams.
package events

import (
	"encoding/json"
	"sync"
)

// Event is one thing that happened, about one project.
type Event struct {
	Type    string `json:"type"`
	Project string `json:"project,omitempty"`
	Data    any    `json:"data,omitempty"`
}

// Hub delivers events to subscribers. A slow subscriber loses events
// (its channel is full) rather than blocking everyone.
type Hub struct {
	mu   sync.Mutex
	subs map[chan []byte]struct{}
}

// New makes a hub.
func New() *Hub { return &Hub{subs: map[chan []byte]struct{}{}} }

// Publish sends e to every subscriber.
func (h *Hub) Publish(e Event) {
	b, err := json.Marshal(e)
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.subs {
		select {
		case c <- b:
		default:
		}
	}
}

// Subscribe returns a channel of encoded events and a function that ends it.
func (h *Hub) Subscribe() (<-chan []byte, func()) {
	c := make(chan []byte, 256)
	h.mu.Lock()
	h.subs[c] = struct{}{}
	h.mu.Unlock()
	return c, func() {
		h.mu.Lock()
		delete(h.subs, c)
		h.mu.Unlock()
	}
}
