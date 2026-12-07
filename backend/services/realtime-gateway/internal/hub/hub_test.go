package hub

import (
	"sync/atomic"
	"testing"
)

func conn(user string, closed *atomic.Int32) *Conn {
	return &Conn{User: user, Out: make(chan []byte, QueueSize), Close: func(string) { closed.Add(1) }}
}

func TestDeliver_ReachesOnlyTheNamedUsersConnections(t *testing.T) {
	h := New()
	var c atomic.Int32
	a1, a2, b := conn("a", &c), conn("a", &c), conn("b", &c)
	h.Add(a1)
	h.Add(a2)
	h.Add(b)
	if n := h.Deliver([]string{"a"}, []byte("x")); n != 2 {
		t.Fatalf("delivered %d", n)
	}
	if len(b.Out) != 0 || len(a1.Out) != 1 || len(a2.Out) != 1 {
		t.Fatal("wrong recipients")
	}
	if n := h.Deliver([]string{"nobody"}, []byte("x")); n != 0 {
		t.Fatalf("delivered to nobody: %d", n)
	}
}

func TestSlowConsumerIsClosedNotWaitedFor(t *testing.T) {
	h := New()
	var closed atomic.Int32
	c := conn("a", &closed)
	h.Add(c)
	for i := 0; i < QueueSize; i++ {
		h.Deliver([]string{"a"}, []byte("x"))
	}
	if closed.Load() != 0 {
		t.Fatal("closed too early")
	}
	h.Deliver([]string{"a"}, []byte("overflow")) // must not block
	if closed.Load() != 1 {
		t.Fatalf("slow consumer not closed: %d", closed.Load())
	}
}

func TestPerUserCapEvictsTheOldest(t *testing.T) {
	h := New()
	var closed atomic.Int32
	first := conn("a", &closed)
	h.Add(first)
	for i := 0; i < MaxConnsPerUser; i++ {
		h.Add(conn("a", &closed))
	}
	if closed.Load() != 1 || h.Count() != MaxConnsPerUser {
		t.Fatalf("closed %d, open %d", closed.Load(), h.Count())
	}
	h.Remove(first) // removing an evicted connection is harmless
	if h.Count() != MaxConnsPerUser {
		t.Fatalf("open %d", h.Count())
	}
}
