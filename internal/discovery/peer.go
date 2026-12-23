package discovery

import "time"

type Peer struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	IP       string    `json:"ip"`
	Port     int       `json:"port"`
	Protocol string    `json:"protocol,omitempty"`
	URL      string    `json:"url,omitempty"`
	LastSeen time.Time `json:"last_seen"`
	// Fingerprint identifies the device's key; Address is set when added by hand.
	Fingerprint string `json:"fingerprint,omitempty"`
	Address     string `json:"address,omitempty"`
}
