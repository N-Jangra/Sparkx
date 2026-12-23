//go:build !android

package netaddr

import (
	"net"
	"runtime"
	"strings"
)

// virtualMAC spots VM host adapters on Windows, which calls them plain
// "Ethernet 2". Elsewhere their names are enough.
func virtualMAC(mac net.HardwareAddr) bool {
	return runtime.GOOS == "windows" && hostAdapterMAC(mac)
}

func hostAdapterMAC(mac net.HardwareAddr) bool {
	s := mac.String()
	for _, p := range []string{"0a:00:27", "00:50:56", "00:15:5d"} { // VirtualBox, VMware, Hyper-V
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

func interfaces() []Addr {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []Addr
	for _, i := range ifaces {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := i.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			if n, ok := addr.(*net.IPNet); ok && n.IP.To4() != nil && len(n.Mask) == net.IPv4len {
				out = append(out, Addr{Name: i.Name, IP: n.IP.To4(), Mask: n.Mask, CanBroadcast: i.Flags&net.FlagBroadcast != 0, Virtual: virtualMAC(i.HardwareAddr)})
			}
		}
	}
	return out
}
