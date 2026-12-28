package netcards

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

// speeds returns the link speed in Mbit/s of each card (by index) that reports one.
func speeds() map[int]int {
	out := map[int]int{}
	size := uint32(15000)
	var buf []byte
	for range 3 {
		buf = make([]byte, size)
		err := windows.GetAdaptersAddresses(windows.AF_UNSPEC, windows.GAA_FLAG_SKIP_ANYCAST|windows.GAA_FLAG_SKIP_MULTICAST|
			windows.GAA_FLAG_SKIP_DNS_SERVER, 0, (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0])), &size) // #nosec G103 -- as the call takes it
		if err == nil {
			break
		}
		if !errors.Is(err, windows.ERROR_BUFFER_OVERFLOW) {
			return out
		}
		buf = nil
	}
	if buf == nil {
		return out
	}
	for a := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0])); a != nil; a = a.Next { // #nosec G103 -- filled above
		index := int(a.IfIndex)
		if index == 0 {
			index = int(a.Ipv6IfIndex)
		}
		// an unknown speed is all bits set
		if mbps := a.TransmitLinkSpeed / 1_000_000; mbps > 0 && mbps <= 1_000_000 {
			out[index] = int(mbps)
		}
	}
	return out
}
