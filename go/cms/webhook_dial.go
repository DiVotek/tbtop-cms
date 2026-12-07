package cms

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"
)

// errWebhookNonPublic refuses a webhook send to a loopback, private or
// reserved address: the same policy as tbtop/admin's media URL import, which
// keeps it internal.
var errWebhookNonPublic = errors.New("cms: a webhook may not target a non-public address")

var webhookDenied = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"),
}

// publicAddr is whether ip is a public unicast address.
func publicAddr(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return false
	}
	for _, prefix := range webhookDenied {
		if prefix.Contains(ip) {
			return false
		}
	}

	return true
}

// webhookTransport dials public addresses only, checked at dial time so a
// redirect or a DNS answer that changes after cms:webhook:add is covered.
var webhookTransport = &http.Transport{
	Proxy: nil,
	DialContext: (&net.Dialer{
		Timeout: 10 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			addr, err := netip.ParseAddrPort(address)
			if err != nil || !publicAddr(addr.Addr()) {
				return errWebhookNonPublic
			}

			return nil
		},
	}).DialContext,
	TLSHandshakeTimeout: 10 * time.Second,
}
