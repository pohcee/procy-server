#!/bin/bash
# test/run.sh SCENARIO...: runs scenarios of scenarios.mjs in the networks of net.sh (which has the settings), with a
# real procy-direct, STUN server and Chrome. Needs nothing but unprivileged user namespaces. MAX_BROWSERS, BIG (bytes).
# PROCY=1: with a Procy server on the internet and the Procy client on the devices, instead of procy-direct alone.
# BROWSER=dev2: the browser is in the network of the devices.
# CLI=FILE: with PROCY, runs procy.sh with this procy program in place of the browser and the scenarios.
# TUNNEL_PATH, TOKEN_PATH: with PROCY, how the tunnels and the page's tokens let connections go: direct, direct_first, relay.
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
{"target":"127.0.0.1:8090","dir":"$T/$d","device":"$d","unchecked_tokens":true,
 "stun":[$stun],"max_browsers":${MAX_BROWSERS:-16}$port}
X
done
if [ -n "$PROCY" ]; then
	(cd ../../.. && go build -o "$T/rportd" ./cmd/rportd && go build -o "$T/rport" ./cmd/rport)
	openssl genpkey -algorithm ed25519 -out "$T/token.pem"
	key=$(openssl pkey -in "$T/token.pem" -pubout -outform DER | tail -c 32 | basenc --base64url | tr -d =)
	echo "{\"keys\":[{\"id\":\"k1\",\"key\":\"$key\"}],\"origins\":[\"http://127.0.0.1:8000\"]}" >"$T/setting"
	printf '[server]\naddress = "203.0.113.1:8080"\nkey_seed = "test"\nauth = "test:test-password"\ndata_dir = "%s"\nallow_root = true
[logging]\nlog_level = "debug"\nlog_file = "%s"\n[api]\naddress = "203.0.113.1:3000"\nauth = "admin:test-password"
jwt_secret = "test-secret-0123456789abcdef-0123456789"\n[direct]\nstun_listen = "%s"\nstun_servers = [%s]\n' "$T/server" "$T/log-server" \
		"${IPV6:+[::]}:3478" "${stun//stun:/}" >"$T/rportd.conf"
	for d in dev dev2; do
		n=1; [ $d = dev2 ] && n=2
		forwarded=null; [ -z "$PORT" ] || forwarded="{\"udp_port\":4000,\"outside_port\":400$n}"
		mkdir -p "$T/data-$d/direct"; rm -rf "${T:?}/$d"; ln -s "data-$d/direct" "$T/$d" # /var/lib/procy-direct can't be made here
		printf '[client]\nserver = "203.0.113.1:8080"\nauth = "test:test-password"\nid = "%s"\nname = "%s"\ndata_dir = "%s"
allow_root = true\n[logging]\nlog_level = "debug"\nlog_file = "%s"\n' $d $d "$T/data-$d" "$T/log-$d" >"$T/rport-$d.conf"
		echo "{\"tunnel\":{\"name\":\"test\",\"target\":\"127.0.0.1:8090\",\"enabled\":true,\"path\":\"${TUNNEL_PATH:-direct}\"},\"forwarded\":$forwarded}" >"$T/direct-$d"
	done
	rm -f "$T"/log-*
	export PROCY="$T"
fi
export T
unshare -Urnm test/net.sh bash -c '
	if [ -n "$PROCY" ]; then
		ip netns exec inet "$T/rportd" -c "$T/rportd.conf" >"$T/out-server" 2>&1 &
		put() { ip netns exec inet curl -sf -u admin:test-password -X PUT -H "Content-Type: application/json" --data "@$T/$1" http://203.0.113.1:3000/api/v1/$2; }
		for i in $(seq 50); do put setting organization/direct >/dev/null && break; sleep 0.2; done
		for d in dev dev2; do ip netns exec $d "$T/rport" -c "$T/rport-$d.conf" >"$T/out-$d" 2>&1 & done
		for i in $(seq 100); do [ $(grep -l "Connected" "$T"/log-dev "$T"/log-dev2 2>/dev/null | wc -l) = 2 ] && break; sleep 0.2; done
		for d in dev dev2; do put direct-$d clients/$d/direct >"$T/set-$d"; done
	else
		ip netns exec inet "$T/lab" stun &
		for d in dev dev2; do ip netns exec $d "$T/procy-direct" -config "$T/config-$d" 2>"$T/log-$d" & done
	fi
	sleep 1
	for d in dev dev2; do
		ip netns exec $d "$T/lab" agent /run/$d.sock 127.0.0.1:8090 "$T/files" "$T/$d/program.json" 2>"$T/agent-$d.log" &
	done
	sleep 0.5
	[ -z "$PROCY" ] || { echo -n "check: "; ip netns exec inet curl -s -u admin:test-password -X POST http://203.0.113.1:3000/api/v1/clients/dev/direct/check; echo; }
	if [ -n "$CLI" ]; then
		ip netns exec dev python3 -m http.server -b 127.0.0.1 -d "$T/files" 9000 >/dev/null 2>&1 &
		sleep 0.5; ip netns exec ${BROWSER:-br} test/procy.sh; r=$?
	else ip netns exec ${BROWSER:-br} node test/browser.mjs /run "$T/sums" "$@"; r=$?; fi
	kill $(jobs -p); exit $r' x "$@"
