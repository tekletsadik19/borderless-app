// Package hub tracks who is connected and queues events to them. It never
// blocks a publisher: a connection that cannot keep up is closed, and its
// client reconnects and catches up from the owning service.
package hub

import (
	"sync"
)

// MaxConnsPerUser caps a person's open connections (phone, tablet, a stuck
// old socket). The oldest is closed when a new one arrives.
const MaxConnsPerUser = 5

// QueueSize is how many events may wait for one slow connection.
const QueueSize = 32

// Conn is one open connection.
type Conn struct {
	User string
	Out  chan []byte
	// Close ends the connection with a reason. It must be safe to call twice.
	Close func(reason string)
}

// Hub is the set of open connections.
type Hub struct {
	mu    sync.Mutex
	conns map[string][]*Conn
}

// New makes an empty hub.
func New() *Hub { return &Hub{conns: map[string][]*Conn{}} }

// Add registers a connection, evicting the person's oldest if they are at the cap.
func (h *Hub) Add(c *Conn) {
	h.mu.Lock()
	list := append(append([]*Conn(nil), h.conns[c.User]...), c)
	var evicted []*Conn
	for len(list) > MaxConnsPerUser {
		evicted = append(evicted, list[0])
		list = list[1:]
	}
	h.conns[c.User] = list
	h.mu.Unlock()
	for _, e := range evicted {
		e.Close("too many connections")
	}
}

// Remove unregisters a connection.
func (h *Hub) Remove(c *Conn) {
	h.mu.Lock()
	defer h.mu.Unlock()
	list := h.conns[c.User]
	for i, x := range list {
		if x == c {
			list = append(list[:i:i], list[i+1:]...)
			break
		}
	}
	if len(list) == 0 {
		delete(h.conns, c.User)
		return
	}
	h.conns[c.User] = list
}

// Deliver queues frame to every open connection of the given users and returns
// how many it reached. A connection whose queue is full is closed.
func (h *Hub) Deliver(users []string, frame []byte) int {
	var targets, slow []*Conn
	h.mu.Lock()
	for _, u := range users {
		targets = append(targets, h.conns[u]...)
	}
	h.mu.Unlock()
	n := 0
	for _, c := range targets {
		select {
		case c.Out <- frame:
			n++
		default:
			slow = append(slow, c)
		}
	}
	for _, c := range slow {
		c.Close("slow consumer")
	}
	return n
}

// Count is the number of open connections.
func (h *Hub) Count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, l := range h.conns {
		n += len(l)
	}
	return n
}
