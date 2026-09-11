package discovery

import (
	"context"
	"testing"
	"time"
)

func TestRegistryAddAndGet(t *testing.T) {
	r := NewRegistry()
	peer := Peer{ID: "p1", Name: "Alice", IP: "192.168.1.2", Port: 53317}
	r.Add(peer)

	got, ok := r.Get("p1")
	if !ok {
		t.Fatal("expected to find peer p1")
	}
	if got.Name != "Alice" {
		t.Errorf("name = %q, want Alice", got.Name)
	}
	if got.LastSeen.IsZero() {
		t.Error("LastSeen should be set after Add")
	}
}

func TestRegistryList(t *testing.T) {
	r := NewRegistry()
	r.Add(Peer{ID: "a", Name: "A", IP: "10.0.0.1", Port: 1000})
	r.Add(Peer{ID: "b", Name: "B", IP: "10.0.0.2", Port: 2000})

	peers := r.List()
	if len(peers) != 2 {
		t.Fatalf("len = %d, want 2", len(peers))
	}
}

func TestRegistryRemove(t *testing.T) {
	r := NewRegistry()
	r.Add(Peer{ID: "x", Name: "X", IP: "10.0.0.1", Port: 1000})
	r.Remove("x")

	if _, ok := r.Get("x"); ok {
		t.Error("expected peer x to be removed")
	}
	if len(r.List()) != 0 {
		t.Error("expected empty list after remove")
	}
}

func TestRegistryAddOverwrites(t *testing.T) {
	r := NewRegistry()
	r.Add(Peer{ID: "a", Name: "Old", IP: "10.0.0.1", Port: 1000})
	r.Add(Peer{ID: "a", Name: "New", IP: "10.0.0.1", Port: 1000})

	got, _ := r.Get("a")
	if got.Name != "New" {
		t.Errorf("name = %q, want New", got.Name)
	}
	if len(r.List()) != 1 {
		t.Errorf("list len = %d, want 1", len(r.List()))
	}
}

func TestRegistryTTLCleanup(t *testing.T) {
	r := NewRegistry()
	r.Add(Peer{ID: "stale", Name: "Stale", IP: "10.0.0.1", Port: 1000})

	// Manually backdate LastSeen
	r.mu.Lock()
	p := r.peers["stale"]
	p.LastSeen = time.Now().UTC().Add(-2 * time.Minute)
	r.peers["stale"] = p
	r.mu.Unlock()

	r.Add(Peer{ID: "fresh", Name: "Fresh", IP: "10.0.0.2", Port: 2000})

	r.removeStale(30 * time.Second)

	if _, ok := r.Get("stale"); ok {
		t.Error("expected stale peer to be removed")
	}
	if _, ok := r.Get("fresh"); !ok {
		t.Error("expected fresh peer to remain")
	}
}

func TestRegistryStartCleanup(t *testing.T) {
	r := NewRegistry()
	r.Add(Peer{ID: "old", Name: "Old", IP: "10.0.0.1", Port: 1000})

	r.mu.Lock()
	p := r.peers["old"]
	p.LastSeen = time.Now().UTC().Add(-5 * time.Minute)
	r.peers["old"] = p
	r.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	go r.StartCleanup(ctx, 1*time.Second, 50*time.Millisecond)

	time.Sleep(200 * time.Millisecond)

	if _, ok := r.Get("old"); ok {
		t.Error("expected stale peer to be cleaned up by StartCleanup")
	}
}
