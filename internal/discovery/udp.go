package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"time"

	"github.com/estra/sparkx/internal/netaddr"
)

const (
	defaultBroadcastPort = 53318
	broadcastInterval    = 5 * time.Second
	maxUDPPacket         = 4096
)

type udpAnnouncement struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
	Reply    bool   `json:"reply,omitempty"` // answers are never answered
	FP       string `json:"fp,omitempty"`    // certificate fingerprint
}

// UDPBroadcaster sends periodic UDP broadcast packets as a fallback discovery mechanism.
type UDPBroadcaster struct {
	id            string
	name          string
	servicePort   int
	broadcastPort int
	protocol      string
	conn          *net.UDPConn
	// Fingerprint of this device's certificate, set before Start.
	Fingerprint string
}

func NewUDPBroadcaster(id, name string, servicePort, broadcastPort int) *UDPBroadcaster {
	return NewUDPBroadcasterWithProtocol(id, name, servicePort, broadcastPort, "https")
}

func NewUDPBroadcasterWithProtocol(id, name string, servicePort, broadcastPort int, protocol string) *UDPBroadcaster {
	if broadcastPort == 0 {
		broadcastPort = defaultBroadcastPort
	}
	return &UDPBroadcaster{
		id:            id,
		name:          name,
		servicePort:   servicePort,
		broadcastPort: broadcastPort,
		protocol:      protocol,
	}
}

func (b *UDPBroadcaster) Start(ctx context.Context) error {
	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return fmt.Errorf("udp broadcast socket: %w", err)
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
		ID:       b.id,
		Name:     b.name,
		Port:     b.servicePort,
		Protocol: b.protocol,
		FP:       b.Fingerprint,
	})

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			// Re-read every time: hotspots and cables come and go.
			for _, ip := range broadcastTargets(netaddr.LAN()) {
				if _, err := b.conn.WriteToUDP(payload, &net.UDPAddr{IP: ip, Port: b.broadcastPort}); err != nil {
					slog.Debug("udp broadcast send failed", "to", ip, "error", err)
				}
			}
		}
	}
}

// broadcastTargets covers every local network. 255.255.255.255 alone follows
// the default route, which on a hotspot phone is mobile data.
func broadcastTargets(addrs []netaddr.Addr) []net.IP {
	targets := []net.IP{net.IPv4bcast}
	for _, a := range addrs {
		if ip := a.Broadcast(); a.CanBroadcast && ip != nil {
			targets = append(targets, ip)
		}
	}
	return targets
}

// UDPListener listens for UDP broadcast discovery packets.
type UDPListener struct {
	broadcastPort int
	localID       string
	reply         []byte
}

// SetReply makes the listener answer each announcement directly, so two
// devices find each other even when broadcasts only get through one way.
func (l *UDPListener) SetReply(name string, servicePort int, protocol, fingerprint string) {
	l.reply, _ = json.Marshal(udpAnnouncement{ID: l.localID, Name: name, Port: servicePort, Protocol: protocol, FP: fingerprint, Reply: true})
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

		if l.reply != nil && !ann.Reply {
			_, _ = conn.WriteToUDP(l.reply, &net.UDPAddr{IP: remoteAddr.IP, Port: l.broadcastPort})
		}

		onPeer(Peer{
			Fingerprint: ann.FP,
			ID:          ann.ID,
			Name:        ann.Name,
			IP:          remoteAddr.IP.String(),
			Port:        ann.Port,
			Protocol:    protocolOrHTTP(ann.Protocol),
			URL:         fmt.Sprintf("%s://%s:%d", protocolOrHTTP(ann.Protocol), remoteAddr.IP.String(), ann.Port),
		})
	}
}

func protocolOrHTTP(protocol string) string {
	if protocol == "https" {
		return protocol
	}
	return "http"
}
