// Package netaddr finds the addresses other devices can reach this one on,
// including phone hotspot, USB tethering and direct cable links.
package netaddr

import (
	"net"
	"strings"
)

// Addr is one IPv4 address of an interface that is up.
type Addr struct {
	Name         string
	IP           net.IP
	Mask         net.IPMask
	CanBroadcast bool
	Virtual      bool // a VM or VPN adapter that its name does not give away
}

// Broadcast returns the subnet broadcast address.
func (a Addr) Broadcast() net.IP {
	ip := a.IP.To4()
	if ip == nil || len(a.Mask) != net.IPv4len {
		return nil
	}
	out := make(net.IP, net.IPv4len)
	for i := range out {
		out[i] = ip[i] | ^a.Mask[i]
	}
	return out
}

// Prefixes of lower-cased interface names: Linux, Android and Windows.
var (
	cellularPrefixes = []string{"rmnet", "ccmni", "pdp", "wwan", "clat", "v4-", "r_rmnet", "cellular"}
	virtualPrefixes  = []string{"docker", "br-", "veth", "virbr", "vbox", "vmnet", "tun", "tap", "wg", "tailscale", "zt", "dummy",
		"vethernet", "virtualbox", "vmware", "zerotier", "wireguard", "openvpn", "npcap", "bluetooth"}
	// "local area connection" is where Windows puts its own mobile hotspot.
	localPrefixes = []string{"wl", "wi-fi", "wifi", "en", "eth", "ap", "swlan", "softap", "rndis", "usb", "ncm", "p2p", "bt-pan", "local area connection"}
)

func hasPrefix(name string, prefixes []string) bool {
	name = strings.ToLower(name)
	for _, p := range prefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// LAN lists addresses on local networks. Mobile data is left out: nothing
// there can reach this device.
func LAN() []Addr {
	var out []Addr
	for _, a := range interfaces() {
		if ip := a.IP.To4(); ip != nil && !ip.IsLoopback() && !hasPrefix(a.Name, cellularPrefixes) {
			out = append(out, a)
		}
	}
	return out
}

// Best returns the address to show to users, or "" without a local network.
func Best() string {
	return pick(LAN(), defaultRouteIP())
}

func pick(addrs []Addr, defaultIP string) string {
	best, bestScore := "", -1
	for _, a := range addrs {
		score := 0
		if !a.Virtual && !hasPrefix(a.Name, virtualPrefixes) {
			score = 1
			if a.IP.IsPrivate() {
				score += 2
			}
			if hasPrefix(a.Name, localPrefixes) {
				score += 4
			}
			if a.IP.String() == defaultIP {
				score += 8
			}
		}
		if score > bestScore {
			best, bestScore = a.IP.String(), score
		}
	}
	return best
}

func defaultRouteIP() string {
	c, err := net.Dial("udp4", "192.0.2.1:9") // no packets are sent
	if err != nil {
		return ""
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).IP.String()
}
