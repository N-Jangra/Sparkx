package discovery

import (
	"context"
	"fmt"
	"strings"

	"github.com/grandcat/zeroconf"
)

type Browser struct{}

func NewBrowser() *Browser {
	return &Browser{}
}

func (b *Browser) Start(ctx context.Context, onPeer func(Peer)) error {
	resolver, err := zeroconf.NewResolver(nil)
	if err != nil {
		return err
	}

	entries := make(chan *zeroconf.ServiceEntry)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case entry, ok := <-entries:
				if !ok || entry == nil {
					return
				}

				peer, ok := peerFromEntry(entry)
				if !ok {
					continue
				}
				onPeer(peer)
			}
		}
	}()

	return resolver.Browse(ctx, serviceType, serviceDomain, entries)
}

func peerFromEntry(entry *zeroconf.ServiceEntry) (Peer, bool) {
	ip := ""
	if len(entry.AddrIPv4) > 0 {
		ip = entry.AddrIPv4[0].String()
	} else if len(entry.AddrIPv6) > 0 {
		ip = entry.AddrIPv6[0].String()
	}
	if ip == "" || entry.Port == 0 {
		return Peer{}, false
	}

	id := entry.Instance
	name := entry.Instance
	protocol := "http"
	fingerprint := ""

	for _, txt := range entry.Text {
		if v, ok := strings.CutPrefix(txt, "id="); ok && v != "" {
			id = v
		}
		if v, ok := strings.CutPrefix(txt, "name="); ok && v != "" {
			name = v
		}
		if v, ok := strings.CutPrefix(txt, "fp="); ok {
			fingerprint = v
		}
		if v, ok := strings.CutPrefix(txt, "protocol="); ok && v != "" {
			protocol = v
		}
	}

	return Peer{
		Fingerprint: fingerprint,
		ID:          id,
		Name:        name,
		IP:          ip,
		Port:        entry.Port,
		Protocol:    protocol,
		URL:         protocolOrHTTP(protocol) + "://" + ip + ":" + fmt.Sprint(entry.Port),
	}, true
}
