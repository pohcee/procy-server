#!/bin/bash
# Run by run.sh with CLI: procy (the program $CLI) in the network of the browser reaches a web server of the first device
# each way that --path knows. WANT: what "direct" must do, "direct" or "refused".
cd "$T"; mkdir -p cli; bad=0
export XDG_CONFIG_HOME="$T/cli" PROCY_HOST=http://127.0.0.1:3000 PROCY_CREDENTIALS=admin:test-password
python3 -c '
import asyncio  # procy accepts a server without TLS on this computer only
async def pipe(r, w):
    try:
        while b := await r.read(1 << 18): w.write(b); await w.drain()
        w.write_eof()
    except Exception: w.close()
async def serve(r, w):
    r2, w2 = await asyncio.open_connection("203.0.113.1", 3000)
    await asyncio.gather(pipe(r, w2), pipe(r2, w)); w.close(); w2.close()
async def main():
    async with await asyncio.start_server(serve, "127.0.0.1", 3000) as s: await s.serve_forever()
asyncio.run(main())' & proxy=$!
trap 'kill $proxy' EXIT; sleep 0.5
get() { # PATH: the big file over one connection
	rm -f got; local s=$(date +%s%N)
	printf 'GET /big HTTP/1.0\r\n\r\n' | "$CLI" --path "$1" connect --stdio dev 9000 >got 2>said; r=$?
	local ms=$((($(date +%s%N) - s) / 1000000))
	size=$(stat -c %s got); echo "$1: exit $r, $size bytes in $ms ms: $(tail -1 said)"
}
expect() { [ "$1" ] || { echo "  FAILED: $2"; bad=1; }; }
full=$(stat -c %s files/big)
get relay; expect "$([ $r = 0 ] && [ $size -gt $full ] && ! grep -q Direct said && echo y)" "through the server"
get direct
if [ "${WANT:-direct}" = direct ]; then expect "$([ $r = 0 ] && [ $size -gt $full ] && grep -q "Direct, not through" said && echo y)" "a direct connection"
else expect "$([ $r = 5 ] && [ $size = 0 ] && echo y)" "a refusal with exit status 5"; fi
rm -f cli/*/direct-failed.json
for i in 1 2; do
	get direct-first; expect "$([ $r = 0 ] && [ $size -gt $full ] && echo y)" "works either way"
	if [ "${WANT:-direct}" = direct ]; then expect "$(grep Direct, said)" "direct"; else expect "$(grep "Through the Procy" said)" "says why not"; fi
done
"$CLI" --path direct-first forward --local 9100 dev 9000 >fwd 2>&1 & f=$!
sleep 2; sums=$(for i in 1 2 3 4; do curl -s http://127.0.0.1:9100/big | sha256sum & done; wait)
sleep 0.5; kill $f
expect "$([ "$(echo "$sums" | sort -u)" = "$(sha256sum <files/big)" ] && echo y)" "four downloads at once through a forward: $sums"
sed 's/^/forward: /' fwd
"$CLI" direct check dev
exit $bad
