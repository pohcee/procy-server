#!/bin/bash
# test/run.sh SCENARIO...: runs scenarios of scenarios.mjs in the networks of net.sh (which has the settings), with a
# real procy-direct, STUN server and Chrome. Needs nothing but unprivileged user namespaces. MAX_BROWSERS, BIG (bytes).
# PROCY=1: with a Procy server on the internet and the Procy client on the devices, instead of procy-direct alone.
# BROWSER=dev2: the browser is in the network of the devices.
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
jwt_secret = "test-secret-0123456789abcdef-0123456789"\n[direct]\nstun_listen = "%s"\n' "$T/server" "$T/log-server" "${IPV6:+[::]}:3478" >"$T/rportd.conf"
	for d in dev dev2; do
		n=1; [ $d = dev2 ] && n=2
		mkdir -p "$T/data-$d"
		printf '[client]\nserver = "203.0.113.1:8080"\nauth = "test:test-password"\nid = "%s"\nname = "%s"\ndata_dir = "%s"
allow_root = true\n[logging]\nlog_level = "debug"\nlog_file = "%s"\n[direct]\nenabled = true\ntarget = "127.0.0.1:8090"
dir = "%s"\nkeys = ["k1:%s"]\nstun = [%s]\nmax_browsers = %s\n' $d $d "$T/data-$d" "$T/log-$d" "$T/$d" "$key" "${stun//stun:/}" \
			"${MAX_BROWSERS:-16}" >"$T/rport-$d.conf"
		[ -z "$PORT" ] || printf 'udp_port = 4000\noutside_port = 400%s\n' $n >>"$T/rport-$d.conf"
	done
	rm -f "$T"/log-*
	export PROCY="$T"
fi
export T
unshare -Urnm test/net.sh bash -c '
	if [ -n "$PROCY" ]; then
		ip netns exec inet "$T/rportd" -c "$T/rportd.conf" >"$T/out-server" 2>&1 &
		put() { ip netns exec inet curl -sf -u admin:test-password -X PUT -H "Content-Type: application/json" --data "@$T/setting" http://203.0.113.1:3000/api/v1/organization/direct; }
		for i in $(seq 50); do put >/dev/null && break; sleep 0.2; done
		for d in dev dev2; do ip netns exec $d "$T/rport" -c "$T/rport-$d.conf" >"$T/out-$d" 2>&1 & done
		for i in $(seq 100); do [ $(grep -l "Connected" "$T"/log-dev "$T"/log-dev2 2>/dev/null | wc -l) = 2 ] && break; sleep 0.2; done
	else
		ip netns exec inet "$T/lab" stun &
		for d in dev dev2; do ip netns exec $d "$T/procy-direct" -config "$T/config-$d" 2>"$T/log-$d" & done
	fi
	sleep 1
	for d in dev dev2; do
		ip netns exec $d "$T/lab" agent /run/$d.sock 127.0.0.1:8090 "$T/files" "$T/$d/program.json" 2>"$T/agent-$d.log" &
	done
	sleep 0.5
	ip netns exec ${BROWSER:-br} node test/browser.mjs /run "$T/sums" "$@"; r=$?
	kill $(jobs -p); exit $r' x "$@"
