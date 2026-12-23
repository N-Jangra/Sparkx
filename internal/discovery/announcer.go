package discovery

import (
	"fmt"

	"github.com/grandcat/zeroconf"
)

const (
	serviceType   = "_sparkx._tcp"
	serviceDomain = "local."
)

type Announcer struct {
	name     string
	id       string
	port     int
	protocol string
	server   *zeroconf.Server
	// Fingerprint of this device's certificate, set before Start.
	Fingerprint string
}

func NewAnnouncer(name, id string, port int) *Announcer {
	return NewAnnouncerWithProtocol(name, id, port, "https")
}

func NewAnnouncerWithProtocol(name, id string, port int, protocol string) *Announcer {
	return &Announcer{
		name: name, id: id, port: port, protocol: protocol,
	}
}

func (a *Announcer) Start() error {
	txt := []string{
		fmt.Sprintf("id=%s", a.id),
		fmt.Sprintf("name=%s", a.name),
		fmt.Sprintf("protocol=%s", a.protocol),
		fmt.Sprintf("fp=%s", a.Fingerprint),
	}

	srv, err := zeroconf.Register(a.name, serviceType, serviceDomain, a.port, txt, nil)
	if err != nil {
		return err
	}

	a.server = srv
	return nil
}

func (a *Announcer) Stop() {
	if a.server != nil {
		a.server.Shutdown()
	}
}
