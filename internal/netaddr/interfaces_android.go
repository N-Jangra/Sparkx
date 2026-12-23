package netaddr

// Android 11+ forbids the netlink calls behind Go's net.Interfaces, so ask
// the C library instead.

/*
#include <ifaddrs.h>
#include <net/if.h>
#include <netinet/in.h>
#include <stdint.h>

static uint32_t ipv4_of(struct sockaddr *sa) {
	return ((struct sockaddr_in *)sa)->sin_addr.s_addr;
}
*/
import "C"

import (
	"net"
	"unsafe"
)

func interfaces() []Addr {
	var list *C.struct_ifaddrs
	if rc, _ := C.getifaddrs(&list); rc != 0 {
		return nil
	}
	defer C.freeifaddrs(list)

	var out []Addr
	for i := list; i != nil; i = i.ifa_next {
		flags := uint(i.ifa_flags)
		if i.ifa_addr == nil || i.ifa_netmask == nil || i.ifa_addr.sa_family != C.AF_INET ||
			flags&C.IFF_UP == 0 || flags&C.IFF_LOOPBACK != 0 {
			continue
		}
		// s_addr is in network byte order, so its bytes are the address.
		ip, mask := C.ipv4_of(i.ifa_addr), C.ipv4_of(i.ifa_netmask)
		out = append(out, Addr{
			Name:         C.GoString(i.ifa_name),
			IP:           net.IP(C.GoBytes(unsafe.Pointer(&ip), 4)),
			Mask:         net.IPMask(C.GoBytes(unsafe.Pointer(&mask), 4)),
			CanBroadcast: flags&C.IFF_BROADCAST != 0,
		})
	}
	return out
}
