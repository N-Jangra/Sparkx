package netaddr

import (
	"net"
	"testing"
)

func addr(name, ip string) Addr {
	return Addr{Name: name, IP: net.ParseIP(ip).To4(), Mask: net.CIDRMask(24, 32)}
}

func TestBroadcast(t *testing.T) {
	if got := addr("ap0", "192.168.43.1").Broadcast().String(); got != "192.168.43.255" {
		t.Fatalf("broadcast = %s", got)
	}
}

func TestPick(t *testing.T) {
	for name, c := range map[string]struct {
		addrs []Addr
		def   string
		want  string
	}{
		"hotspot host":        {[]Addr{addr("swlan0", "192.168.43.1")}, "100.64.1.2", "192.168.43.1"},
		"docker listed first": {[]Addr{addr("docker0", "172.17.0.1"), addr("wlp9s0", "192.168.1.5")}, "", "192.168.1.5"},
		"default route wins":  {[]Addr{addr("enp8s0", "192.168.1.3"), addr("wlp9s0", "10.0.0.5")}, "10.0.0.5", "10.0.0.5"},
		"vpn is default":      {[]Addr{addr("tun0", "10.8.0.2"), addr("wlan0", "192.168.1.9")}, "10.8.0.2", "192.168.1.9"},
		"windows wsl and vpn": {[]Addr{addr("vEthernet (WSL)", "172.20.0.1"), addr("Wi-Fi", "192.168.1.5")}, "", "192.168.1.5"},
		"windows virtualbox":  {[]Addr{{Name: "Ethernet 2", IP: net.ParseIP("192.168.56.1").To4(), Virtual: true}, addr("Wi-Fi", "192.168.1.5")}, "", "192.168.1.5"},
		"windows hotspot":     {[]Addr{addr("Local Area Connection* 10", "192.168.137.1")}, "100.64.1.2", "192.168.137.1"},
		"none":                {nil, "", ""},
	} {
		if got := pick(c.addrs, c.def); got != c.want {
			t.Errorf("%s: got %q want %q", name, got, c.want)
		}
	}
}
