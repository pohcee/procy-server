#!/bin/bash
# test/run.sh SCENARIO...: runs scenarios of scenarios.mjs in the networks of net.sh (which has the settings), with a
# real procy-direct, STUN server and Chrome. Needs nothing but unprivileged user namespaces. MAX_BROWSERS, BIG (bytes).
# PORT=1: the devices have a UDP port that natA may forward (FORWARD in net.sh).
set -e
cd "$(dirname "$0")/.."
T=${TMP_DIR:-$(mktemp -d)}; mkdir -p "$T"
[ -n "$TMP_DIR" ] || trap 'rm -rf "$T"' EXIT
(cd .. && go build -o "$T/procy-direct" ./cmd/procy-direct && go build -o "$T/lab" ./test/lab)
npm run -s build >/dev/null 2>&1
if [ ! -f "$T/sums" ]; then
	mkdir -p "$T/files"
	"$T/lab" files "$T/files" f1:100 f2:262144 f3:262145 empty:0 mid:5000000 "f 4/ü%.x:1500000" big:${BIG:-200000000} \
		$(for i in $(seq 1000); do echo "many/$i:$((RANDOM * 20))"; done) >"$T/sums"
fi
stun='"stun:203.0.113.1:3478"'; [ -n "$IPV6" ] && stun="$stun, \"stun:[2600:c::1]:3478\""
for d in dev dev2; do
	n=1; [ $d = dev2 ] && n=2
	port=; [ -n "$PORT" ] && port=", \"udp_port\": 4000, \"outside_port\": 400$n"
	cat >"$T/config-$d" <<X
{"target":"127.0.0.1:8090","dir":"$T/$d","device":"$d",
 "stun":[$stun],"max_browsers":${MAX_BROWSERS:-16}$port}
X
done
export T
unshare -Urnm test/net.sh bash -c '
	ip netns exec inet "$T/lab" stun &
	for d in dev dev2; do ip netns exec $d "$T/procy-direct" -config "$T/config-$d" 2>"$T/log-$d" & done
	sleep 1
	for d in dev dev2; do
		ip netns exec $d "$T/lab" agent /run/$d.sock 127.0.0.1:8090 "$T/files" "$T/$d/program.json" 2>"$T/agent-$d.log" &
	done
	sleep 0.5
	ip netns exec br node test/browser.mjs /run "$T/sums" "$@"; r=$?
	kill $(jobs -p); exit $r' x "$@"
