package daemon

import (
	"context"
	"net"
	"sync"
	"time"

	"github.com/pion/stun/v4"
)

const stunTry = 500 * time.Millisecond

// askSTUN asks all servers from one port: whether any answers, and whether those that do see the same outside port. A
// router that uses another one for each destination stands in the way of most direct connections. same is nil with fewer
// than two answers over IPv4.
func askSTUN(ctx context.Context, servers []string) (answers, same *bool) {
	no := false
	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return &no, nil
	}
	defer conn.Close()
	var mu sync.Mutex
	asked := map[[stun.TransactionIDSize]byte]string{}
	var reqs []func()
	var wg sync.WaitGroup
	for _, s := range servers {
		wg.Go(func() {
			host, port, err := net.SplitHostPort(s)
			if err != nil {
				return
			}
			p, err := net.DefaultResolver.LookupPort(ctx, "udp", port)
			if err != nil {
				return
			}
			ips, _ := net.DefaultResolver.LookupIP(ctx, "ip4", host)
			if len(ips) == 0 {
				return
			}
			to := &net.UDPAddr{IP: ips[0], Port: p}
			m := stun.MustBuild(stun.TransactionID, stun.BindingRequest)
			mu.Lock()
			defer mu.Unlock()
			asked[m.TransactionID] = to.String()
			reqs = append(reqs, func() { _, _ = conn.WriteToUDP(m.Raw, to) })
		})
	}
	wg.Wait()
	seen := map[string]string{} // by server
	buf := make([]byte, 1500)
	for len(seen) < len(asked) && ctx.Err() == nil {
		for _, send := range reqs {
			send()
		}
		until := time.Now().Add(stunTry)
		if d, ok := ctx.Deadline(); ok && d.Before(until) {
			until = d
		}
		_ = conn.SetReadDeadline(until)
		for len(seen) < len(asked) {
			n, _, err := conn.ReadFromUDP(buf)
			if ne, ok := err.(net.Error); ok && ne.Timeout() { //nolint:errorlint // straight from the socket
				break
			}
			if err != nil {
				if time.Now().After(until) {
					break
				}
				continue // Windows reports ports that can't be reached here
			}
			m := &stun.Message{Raw: append([]byte(nil), buf[:n]...)}
			var a stun.XORMappedAddress
			if m.Decode() == nil && asked[m.TransactionID] != "" && a.GetFrom(m) == nil {
				seen[asked[m.TransactionID]] = a.String()
			}
		}
	}
	ok := len(seen) > 0
	if len(seen) < 2 {
		return &ok, nil
	}
	outside := map[string]bool{}
	for _, a := range seen {
		outside[a] = true
	}
	one := len(outside) == 1
	return &ok, &one
}
