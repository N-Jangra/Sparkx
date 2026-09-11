package discovery

import (
	"context"
	"sync"
	"time"
)

type Registry struct {
	mu    sync.RWMutex
	peers map[string]Peer
}

func NewRegistry() *Registry {
	return &Registry{
		peers: make(map[string]Peer),
	}
}

func (r *Registry) Add(peer Peer) {
	r.mu.Lock()
	defer r.mu.Unlock()
	peer.LastSeen = time.Now().UTC()
	r.peers[peer.ID] = peer
}

func (r *Registry) Remove(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.peers, id)
}

func (r *Registry) Get(id string) (Peer, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	peer, ok := r.peers[id]
	return peer, ok
}

func (r *Registry) List() []Peer {
	r.mu.RLock()
	defer r.mu.RUnlock()

	peers := make([]Peer, 0, len(r.peers))
	for _, peer := range r.peers {
		peers = append(peers, peer)
	}
	return peers
}

func (r *Registry) StartCleanup(ctx context.Context, ttl, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.removeStale(ttl)
		}
	}
}

func (r *Registry) removeStale(ttl time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()

	now := time.Now().UTC()
	for id, peer := range r.peers {
		if now.Sub(peer.LastSeen) > ttl {
			delete(r.peers, id)
		}
	}
}
