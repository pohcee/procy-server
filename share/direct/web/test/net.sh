#!/bin/bash
# Two private networks behind their own routers and an internet between them, as network namespaces of an ordinary user:
#   devices 10.1.0.2, 10.1.0.3 - natA 203.0.113.10 = internet, STUN 203.0.113.1 = natB 203.0.113.20 - browser 10.2.0.2
# Run through run.sh. NAT_A, NAT_B: easy (a port stays the same for every destination) or hard (another random one for
# each). BLOCK_UDP=1: the browser's router lets no UDP out; BLOCK_UDP_A=1: that of the devices. DELAY: round trip in ms. RATE: the device's upload, such as
# 50mbit. LOSS: percent. QUEUE: how many packets wait at the RATE; else what takes 100 ms. FORWARD=1: natA forwards UDP port 4001 to port 4000 of the first device and 4002 to that of the
# second; FORWARD=full also lets what the devices send from there leave from the same outside port. IPV6=1: every network
# has IPv6 too, behind firewalls that let only answers in.
set -e
mount -t tmpfs tmpfs /run
mkdir -p /run/netns
ip link set lo up
for n in dev dev2 natA inet natB br; do ip netns add $n; ip -n $n link set lo up; done
wire() { ip link add "$2" netns "$1" type veth peer name "$4" netns "$3"; ip -n "$1" link set "$2" up; ip -n "$3" link set "$4" up; }
ip -n natA link add lan type bridge; ip -n natA link set lan up
wire dev eth0 natA lan1; wire dev2 eth0 natA lan2; ip -n natA link set lan1 master lan; ip -n natA link set lan2 master lan
 wire natA wan inet pa; wire natB wan inet pb; wire br eth0 natB lan
ip -n dev addr add 10.1.0.2/24 dev eth0; ip -n dev route add default via 10.1.0.1
ip -n dev2 addr add 10.1.0.3/24 dev eth0; ip -n dev2 route add default via 10.1.0.1
ip -n natA addr add 10.1.0.1/24 dev lan; ip -n natA addr add 203.0.113.10/24 dev wan
ip -n br addr add 10.2.0.2/24 dev eth0; ip -n br route add default via 10.2.0.1
ip -n natB addr add 10.2.0.1/24 dev lan; ip -n natB addr add 203.0.113.20/24 dev wan
ip -n inet link add br0 type bridge; ip -n inet link set pa master br0; ip -n inet link set pb master br0
ip -n inet addr add 203.0.113.1/24 dev br0; ip -n inet link set br0 up
nat() {
	local how=masquerade pre= post=; [ "$2" = hard ] && how="masquerade fully-random"
	if [ "$1" = natA ] && [ -n "$FORWARD" ]; then
		pre='iifname "wan" udp dport 4001 dnat to 10.1.0.2:4000; iifname "wan" udp dport 4002 dnat to 10.1.0.3:4000;'
		[ "$FORWARD" = full ] && post='oifname "wan" ip saddr 10.1.0.2 udp sport 4000 snat to 203.0.113.10:4001;
			oifname "wan" ip saddr 10.1.0.3 udp sport 4000 snat to 203.0.113.10:4002;'
	fi
	ip netns exec "$1" sysctl -qw net.ipv4.ip_forward=1
	ip netns exec "$1" nft -f - <<X
table ip t {
	chain c_post { type nat hook postrouting priority 100; $post oifname "wan" $how; }
	chain c_pre { type nat hook prerouting priority -100; $pre }
	chain c_fwd { type filter hook forward priority 0; policy drop; $3 iifname "lan" accept; ct state established,related accept; ct status dnat accept; }
	chain c_in { type filter hook input priority 0; policy drop; iifname "lo" accept; ct state established,related accept; ip protocol icmp accept; }
}
X
}
nat natA "${NAT_A:-easy}" "${BLOCK_UDP_A:+meta l4proto udp drop;}"
nat natB "${NAT_B:-easy}" "${BLOCK_UDP:+meta l4proto udp drop;}"
if [ -n "$IPV6" ]; then
	six() { ip -n "$1" -6 addr add "$2" dev "$3" nodad; }
	six dev 2600:a::2/64 eth0; six dev2 2600:a::3/64 eth0; six natA 2600:a::1/64 lan; six natA 2600:c::a/64 wan
	six br 2600:b::2/64 eth0; six natB 2600:b::1/64 lan; six natB 2600:c::b/64 wan; six inet 2600:c::1/64 br0
	for n in dev dev2; do ip -n $n -6 route add default via 2600:a::1; done; ip -n br -6 route add default via 2600:b::1
	ip -n natA -6 route add default via 2600:c::1; ip -n natB -6 route add default via 2600:c::1
	ip -n natA -6 route add 2600:b::/64 via 2600:c::b; ip -n natB -6 route add 2600:a::/64 via 2600:c::a
	ip -n inet -6 route add 2600:a::/64 via 2600:c::a; ip -n inet -6 route add 2600:b::/64 via 2600:c::b
	for n in natA natB; do
		ip netns exec $n sysctl -qw net.ipv6.conf.all.forwarding=1
		ip netns exec $n nft -f - <<X
table ip6 t {
	chain c_fwd { type filter hook forward priority 0; policy drop; iifname "lan" accept; ct state established,related accept; }
}
X
	done
fi
if [ -n "$DELAY$RATE$LOSS" ]; then
	half=$(( ${DELAY:-0} / 2 ))
	# a queue of 100 ms at the rate, as routers have
	ip netns exec natA tc qdisc add dev wan root netem delay ${half}ms ${LOSS:+loss ${LOSS}%} limit 20000
	ip netns exec natB tc qdisc add dev wan root netem delay ${half}ms limit 20000
	[ -n "$RATE" ] && ip netns exec natA tc qdisc add dev lan ingress 2>/dev/null
	if [ -n "$RATE" ]; then
		if [ -n "$QUEUE" ]; then ip netns exec dev tc qdisc add dev eth0 root netem rate "$RATE" limit "$QUEUE"
		else ip netns exec dev tc qdisc add dev eth0 root tbf rate "$RATE" burst 64kb latency 100ms; fi
	fi
fi
exec "$@"
