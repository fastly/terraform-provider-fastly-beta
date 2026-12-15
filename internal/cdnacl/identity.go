// Package cdnacl contains the entry identity shared by the provider and migrator.
package cdnacl

import (
	"net/netip"
	"strconv"
)

// EntryKey compares addresses by value and keeps the subnet length as part of
// the identity. Invalid input retains its spelling for callers doing validation.
func EntryKey(ip string, subnet int64) string {
	if addr, err := netip.ParseAddr(ip); err == nil {
		ip = addr.String()
	}
	return ip + "|" + strconv.FormatInt(subnet, 10)
}
