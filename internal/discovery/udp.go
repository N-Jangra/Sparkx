package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"time"
)

const (
	defaultBroadcastPort = 53318
	broadcastInterval    = 5 * time.Second
	maxUDPPacket         = 4096
)

type udpAnnouncement struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Port int    `json:"port"`
}

// UDPBroadcaster sends periodic UDP broadcast packets as a fallback discovery mechanism.
type UDPBroadcaster struct {
	id            string
	name          string
	servicePort   int
	broadcastPort int
	conn          *net.UDPConn
}

func NewUDPBroadcaster(id, name string, servicePort, broadcastPort int) *UDPBroadcaster {
	if broadcastPort == 0 {
		broadcastPort = defaultBroadcastPort
	}
	return &UDPBroadcaster{
		id:            id,
		name:          name,
		servicePort:   servicePort,
		broadcastPort: broadcastPort,
	}
}

func (b *UDPBroadcaster) Start(ctx context.Context) error {
	addr := &net.UDPAddr{IP: net.IPv4bcast, Port: b.broadcastPort}
	conn, err := net.DialUDP("udp4", nil, addr)
	if err != nil {
		return fmt.Errorf("udp broadcast dial: %w", err)
	}
	b.conn = conn

	go b.loop(ctx)
	return nil
}

func (b *UDPBroadcaster) loop(ctx context.Context) {
	ticker := time.NewTicker(broadcastInterval)
	defer ticker.Stop()
	defer b.conn.Close()

	payload, _ := json.Marshal(udpAnnouncement{
		ID:   b.id,
		Name: b.name,
		Port: b.servicePort,
	})

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := b.conn.Write(payload); err != nil {
				slog.Debug("udp broadcast send failed", "error", err)
			}
		}
	}
}

// UDPListener listens for UDP broadcast discovery packets.
type UDPListener struct {
	broadcastPort int
	localID       string
}

func NewUDPListener(broadcastPort int, localID string) *UDPListener {
	if broadcastPort == 0 {
		broadcastPort = defaultBroadcastPort
	}
	return &UDPListener{broadcastPort: broadcastPort, localID: localID}
}

func (l *UDPListener) Start(ctx context.Context, onPeer func(Peer)) error {
	addr := &net.UDPAddr{IP: net.IPv4zero, Port: l.broadcastPort}
	conn, err := net.ListenUDP("udp4", addr)
	if err != nil {
		return fmt.Errorf("udp listen: %w", err)
	}

	go l.loop(ctx, conn, onPeer)
	return nil
}

func (l *UDPListener) loop(ctx context.Context, conn *net.UDPConn, onPeer func(Peer)) {
	defer conn.Close()
	buf := make([]byte, maxUDPPacket)

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		n, remoteAddr, err := conn.ReadFromUDP(buf)
		if err != nil {
			continue
		}

		var ann udpAnnouncement
		if err := json.Unmarshal(buf[:n], &ann); err != nil {
			continue
		}

		if ann.ID == l.localID {
			continue
		}

		onPeer(Peer{
			ID:   ann.ID,
			Name: ann.Name,
			IP:   remoteAddr.IP.String(),
			Port: ann.Port,
		})
	}
}
