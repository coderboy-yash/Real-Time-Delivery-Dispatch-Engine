package demoapi

import "testing"

func TestHubKeepsOnlyLatestPerType(t *testing.T) {
	hub := NewHub()
	sub, leave := hub.Subscribe()
	defer leave()

	// A slow browser misses three snapshots...
	hub.Publish(Message{Type: "riders", Data: 1})
	hub.Publish(Message{Type: "riders", Data: 2})
	hub.Publish(Message{Type: "stats", Data: "a"})
	hub.Publish(Message{Type: "riders", Data: 3})

	// ...and gets only the newest of each type, not a backlog.
	got := map[string]any{}
	for _, m := range sub.take() {
		got[m.Type] = m.Data
	}
	if len(got) != 2 || got["riders"] != 3 || got["stats"] != "a" {
		t.Fatalf("got %v, want riders=3 stats=a", got)
	}
	if len(sub.take()) != 0 {
		t.Fatal("pending not cleared after take")
	}
}

func TestHubNeverBlocksAndForgetsLeavers(t *testing.T) {
	hub := NewHub()
	_, leave := hub.Subscribe() // never reads
	for i := 0; i < 10_000; i++ {
		hub.Publish(Message{Type: "riders", Data: i}) // must not block
	}
	leave()
	if n := hub.Subscribers(); n != 0 {
		t.Fatalf("%d subscribers after leaving, want 0", n)
	}
}
