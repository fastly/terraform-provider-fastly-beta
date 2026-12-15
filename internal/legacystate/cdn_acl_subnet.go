package legacystate

import (
	"fmt"
	"net/netip"
	"strconv"
)

// CDNACLSubnet converts an SDKv2 subnet for a known entry IP. An empty string
// requests the API default; an explicit "0" denotes the zero-length mask.
func CDNACLSubnet(ip, subnet string) (bits int64, specified bool, err error) {
	addr, err := netip.ParseAddr(ip)
	if err != nil || addr.Zone() != "" {
		return 0, false, fmt.Errorf("expected an IPv4 or IPv6 address")
	}
	if subnet == "" {
		return 0, false, nil
	}
	n, err := strconv.ParseInt(subnet, 10, 64)
	if err != nil || n < 0 || n > int64(addr.BitLen()) || strconv.FormatInt(n, 10) != subnet {
		return 0, false, fmt.Errorf("expected a decimal subnet between 0 and %d", addr.BitLen())
	}
	return n, true, nil
}
