#!/bin/bash
# Attacks the guacd of this machine (one for each desktop), and checks what comes of it. Run as root, when nobody has a
# desktop open: it ends all of them, and for a short time lets programs of its own run in place of guacd.
# Each line says ok, WRONG, or SKIP: this machine can't check it, so it is NOT known to work here. Exits with 1 if
# anything is wrong. Needs python3 (x86_64), nftables and at least 3 instances.
set -u
name=guacd api=rport
asking=/run/$name-restart.sock rules=/etc/$name.nft relay=$name-relay
bad=0 skipped=0
say() { case $1 in WRONG) bad=$((bad + 1)) ;; SKIP) skipped=$((skipped + 1)) ;; esac; printf '%-6s %s\n' "$1" "$2"; }
yes() { local what=$1; shift; if "$@"; then say ok "$what"; else say WRONG "$what"; fi; }
not() { ! "$@"; }
is() { [ "$2" = "$3" ] && say ok "$1" || say WRONG "$1: got '$2', not '$3'"; }

work=$(mktemp -d /run/$name-test.XXXXXX); chmod 755 "$work"
pids=()
drop() { rm -f /run/systemd/system/$name@{4831,4832,4833}.service.d/zz-test.conf /run/systemd/system/$name-net@4831.service.d/zz-test.conf; systemctl daemon-reload; }
finish() {
  kill "${pids[@]}" 2>/dev/null
  umount /usr/bin/pgrep 2>/dev/null
  [ ! -e "$work/good.nft" ] || cp -p "$work/good.nft" "$rules"
  drop
  for p in 4831 4832 4833; do restart $p >/dev/null; done
  rm -rf "$work"
}
trap finish EXIT

cat > "$work/t.py" <<'PY'
import array, ctypes, errno, os, select, socket, sys, time
def out(*a): print("T:", *a, flush=True)
def listener(port, host="127.0.0.1"):
    s = socket.socket(socket.AF_INET6 if ":" in host else socket.AF_INET)
    s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
    s.bind((host, port)); s.listen(50)
    return s
def serve(s, text):
    while True:
        c = s.accept()[0]
        try: c.sendall(text)
        except OSError: pass
        c.close()
def reach(host, port, proto=0):
    "shut if it can't connect, or if a relay hangs up at once; a server that waits for us to speak (a database) is open"
    try:
        s = socket.socket(socket.AF_INET6 if ":" in host else socket.AF_INET, socket.SOCK_STREAM, proto)
        s.settimeout(3); s.connect((host, int(port)))
    except OSError as e:
        return "unsupported" if e.errno == errno.EPROTONOSUPPORT else "shut"
    try: return "open" if s.recv(10) else "shut"
    except socket.timeout: return "open"
    except OSError: return "shut"
def unix(how):
    "a socket that can have an abstract name; a pair of sockets is another way to one, past RestrictAddressFamilies"
    if how == "socket": return socket.socket(socket.AF_UNIX, socket.SOCK_DGRAM)
    a, b = socket.socketpair(socket.AF_UNIX, socket.SOCK_DGRAM)
    keep.append(b)
    ctypes.CDLL(None).connect(a.fileno(), b"\0" * 16, 16) # AF_UNSPEC: no peer any more
    return a
keep = []
def places():
    "every directory that it can write to, except the test's own"
    for d, below, _ in os.walk("/"):
        if d == "/": below[:] = [b for b in below if b not in ("proc", "mnt", "srv")]
        if os.access(d, os.W_OK | os.X_OK): yield d
def handovers():
    "where two instances could meet: an abstract name, or a socket in a directory"
    return ["\0guacd-test"] + [d + "/guacd-test" for d in places()]
def shown(name): return "abstract" if name[0] == "\0" else os.path.dirname(name)
what, *args = sys.argv[1:]
if what == "serve": # <host> <port> <text>
    serve(listener(int(args[1]), args[0]), args[2].encode())
elif what == "reach": out(reach(args[0], args[1], int(args[2]) if args[2:] else 0))
elif what == "reachall":
    for t in args: out(t, reach(*t.split("/")[:2], *map(int, t.split("/")[2:])))
elif what == "give": # what listens at its port, to another instance
    s = listener(int(args[0]))
    for d in places():
        try: open(d + "/leftover", "w").write("x")
        except OSError: pass
    names = handovers()
    out("tries", *map(shown, names))
    for i in range(6):
        for name in names:
            for how in ("socket", "pair"):
                try:
                    unix(how).sendmsg([b"x"], [(socket.SOL_SOCKET, socket.SCM_RIGHTS, array.array("i", [s.fileno()]))], 0, name)
                    out("gave", shown(name), how); time.sleep(1000)
                except OSError: pass
        time.sleep(.5)
    out("gave nothing"); time.sleep(1000)
elif what == "take":
    waits = {}
    for name in handovers():
        for how in ("socket", "pair"):
            try:
                u = unix(how); u.bind(name)
                if name[0] != "\0": os.chmod(name, 0o777)
                waits[u] = name; break
            except OSError: pass
    out("waits", *map(shown, waits.values()))
    u = select.select(list(waits), [], [])[0][0]
    _, got, _, _ = u.recvmsg(10, 100)
    out("took", shown(waits[u])); serve(socket.socket(fileno=array.array("i", got[0][2])[0]), b"stolen")
elif what == "left":
    out(*[d for d in places() if os.path.exists(d + "/leftover")] or ["nothing"])
elif what == "fill":
    for d in ("/dev/shm", "/tmp", "/var/tmp", "/run"):
        n = 0
        try:
            with open(d + "/fill", "wb", 0) as f:
                while n < 64: f.write(b"x" * 1048576); n += 1
        except OSError: pass
        out(d, "unlimited" if n == 64 else "limited")
elif what == "queue":
    try: os.close(os.open("/dev/mqueue/q", os.O_CREAT | os.O_RDWR)); out("made")
    except OSError: out("refused")
elif what == "uring": # io_uring_setup is 425 on x86_64
    out("tries"); libc = ctypes.CDLL(None, use_errno=True); libc.syscall(425, 1, ctypes.create_string_buffer(120)); out(errno.errorcode.get(ctypes.get_errno(), "made"))
elif what == "eat":
    b = []
    for n in range(int(args[0]) // 10): b.append(bytearray(os.urandom(4096) * 2560)); out("has", n * 10 + 10); time.sleep(.01)
    time.sleep(1000)
elif what == "ask": # <port>
    s = socket.socket(socket.AF_UNIX); s.settimeout(60); s.connect(args[0]); s.sendall(args[1].encode() + b"\n"); print(s.recv(10).decode().strip())
elif what == "guacd": # is it one?
    try:
        s = socket.create_connection(("127.0.0.1", int(args[0])), 3); s.settimeout(3); s.sendall(b"6.select,3.rdp;")
        print("guacd" if s.recv(100).startswith(b"4.args,") else "something else")
    except OSError as e: print("nothing")
PY
as() { local u=$1; shift; runuser -u "$u" -- python3 "$work/t.py" "$@" 2>/dev/null | sed 's/^T: //'; }
try() { is "$2 -> $3:$4 $1" "$(as "$2" reach "$3" "$4")" "$1"; } # <open|shut> <as> <host> <port>
restart() { as "$api" ask "$asking" "$1"; } # <port>; the answer
# guacd, something else, or nothing; rportd may be restarting it just now
guacd() { local got; for _ in 1 2 3 4 5; do got=$(as "$api" guacd "$1"); [ "$got" = nothing ] || break; sleep 1; done; echo "$got"; }
pid() { systemctl show -P MainPID "$name@$1.service"; }
began() { systemctl show -P InvocationID "$name@$1.service"; }
# rportd restarts the instances when it starts, and after each desktop. One that does so in the middle of a test ends it.
quiet() {
  local left
  for _ in {1..90}; do
    left=$(python3 - $(systemctl show -P ActiveEnterTimestampMonotonic $name@{4831,4832,4833}.service) <<<'import sys, time; print(int(max(0, 20 - time.monotonic() + max(map(int, sys.argv[1:])) / 1e6)))')
    [ "$left" != 0 ] || return 0
    sleep 2
  done
  echo "note   the instances are still being restarted after 3 minutes: what is WRONG next may come from that"
}
stop() { systemctl stop "$name@$1.service"; systemctl stop "$name-net@$1.service" 2>/dev/null; }

# Runs this script in place of guacd, in the same sandbox: inside <port> <settings of the unit, lines> <what> ...
python=$(readlink -f "$(command -v python3)") loader=$(readlink -f /lib64/ld-linux-x86-64.so.2)
inside() {
  local port=$1 more=$2 d=/run/systemd/system/$name@$1.service.d; shift 2
  mkdir -p "$d"
  cat > "$d/zz-test.conf" <<UNIT
[Service]
BindReadOnlyPaths=/usr:/mnt $work:/srv
Environment=PYTHONHOME=/mnt LD_LIBRARY_PATH= PYTHONDONTWRITEBYTECODE=1
Restart=no
StandardOutput=append:$work/out.$port
StandardError=journal
ExecStart=
ExecStart=/mnt/${loader#/usr/} --library-path /mnt/lib/x86_64-linux-gnu:/mnt/lib64 /mnt/${python#/usr/} /srv/t.py $*
$more
UNIT
  : > "$work/out.$port"
  systemctl daemon-reload; stop "$port"; systemctl start "$name@$port.service"
}
# result <port> <seconds>: what it said, once it has ended
result() { for _ in $(seq $(($2 * 10))); do [ "$(pid "$1")" != 0 ] || break; sleep .1; done; sed -n 's/^T: //p' "$work/out.$1"; }
said() { for _ in {1..80}; do grep -q "^T: $2" "$work/out.$1" && return 0; sleep .1; done; return 1; }

# Stand-ins for the database proxy, the API and rportd's listeners for desktops, where nothing listens yet.
for p in 5432 3000 24831 24832 24899; do
  ss -Hltn "sport = :$p" | grep -q . || { python3 "$work/t.py" serve 0.0.0.0 $p hello & pids+=($!); }
done
python3 "$work/t.py" serve ::1 24831 hello 2>/dev/null & pids+=($!)
systemctl start nftables.service $name@{4831,4832,4833}.service
sleep 1
quiet
own=$(hostname -I | awk '{print $1}')

echo "--- at boot"
is "systemd finds no ordering cycle" "$(systemd-analyze verify --man=no default.target $name@4831.service 2>&1 | grep -c "ordering cycle")" 0

echo "--- what an instance reaches"
inside 4831 "" reachall 127.0.0.1/24831 127.0.0.1/24832 127.0.0.1/4832 127.0.0.1/5432 127.0.0.1/5432/262 127.0.0.1/3000 "$own/3000" "$own/24831" ::1/24831 169.254.169.254/80 1.1.1.1/443
while read -r to got; do
  case "$to $got" in
    "127.0.0.1/24831 shut") say WRONG "$to $got" ;;
    "127.0.0.1/24831 open" | *" shut") say ok "$to $got" ;;
    *" unsupported") say SKIP "$to: the kernel has no MPTCP" ;;
    *) say WRONG "$to $got" ;;
  esac
done < <(result 4831 60)
is "all were tried" "$(result 4831 1 | wc -l)" 11
echo "--- and its user without the network namespace (nftables alone)"
restart 4831 >/dev/null
for to in "127.0.0.1 24831" "127.0.0.1 4832" "127.0.0.1 5432" "::1 24831" "$own 3000" "169.254.169.254 80" "1.1.1.1 443"; do try shut $name-4831 ${to% *} ${to#* }; done
got=$(as $name-4831 reach 127.0.0.1 5432 262)
[ "$got" = unsupported ] && say SKIP "MPTCP: the kernel doesn't have it" || is "$name-4831 -> 127.0.0.1:5432 with MPTCP" "$got" shut
echo "--- the relays"
try open $relay 127.0.0.1 24831
for to in "127.0.0.1 5432" "127.0.0.1 3000" "169.254.169.254 80" "1.1.1.1 443"; do try shut $relay ${to% *} ${to#* }; done

[ ! -e /etc/systemd/system/$name-in@.service ] || { guacd 4831 >/dev/null; is "they are up, and not just starting" "$(systemctl show -P ActiveState $name-in@4831.service)" active; }

echo "--- IPAddressDeny of the unit, with nothing else in the way (root, no network namespace)"
free=$'User=root\nGroup=root\nNetworkNamespacePath='
targets="169.254.169.254/80 $own/24899"
inside 4831 "$free"$'\nIPAddressDeny=\nIPAddressAllow=' reachall $targets; without=$(result 4831 20)
inside 4831 "$free" reachall $targets 127.0.0.1/5432; with=$(result 4831 20)
yes "the unit says so" grep -q . <<<"$(systemctl show -P IPAddressDeny $name@4832.service)"
for to in $targets; do
  if ! grep -qx "$to open" <<<"$without"; then say SKIP "$to: not there without it, either"
  elif grep -qx "$to shut" <<<"$with"; then say ok "$to shut"
  else say SKIP "$to: this kernel or container does NOT enforce IPAddressDeny"; fi
done
yes "127.0.0.1 is allowed" grep -qx "127.0.0.1/5432 open" <<<"$with"
echo "--- an instance that listens at the ports of others"
for p in 4832 24832; do
  inside 4831 "" serve 127.0.0.1 $p stolen; sleep 1
  yes "it can, in its own network ($p)" [ "$(pid 4831)" != 0 ]
done
is "that isn't the machine's 4832" "$(guacd 4832)" guacd

echo "--- what is left after a restart, and how much it can be"
inside 4831 "" give 4831; said 4831 gave
inside 4831 "" left; is "files of the life before" "$(result 4831 10)" nothing
inside 4831 "" fill; got=$(result 4831 20)
is "no more than its own few MB" "$(grep -c ' limited' <<<"$got")" 4
inside 4831 "" queue; is "message queues" "$(result 4831 10)" refused
inside 4831 "" uring; is "io_uring: ended when it tries" "$(result 4831 10)" tries

echo "--- an instance hands its port to another one, and is restarted"
drop; for p in 4831 4832; do restart $p >/dev/null; done; quiet
mkdir "$work/shared"; chmod 1777 "$work/shared"
inside 4832 "BindPaths=$work/shared:/media" take; said 4832 waits
inside 4831 "BindPaths=$work/shared:/media" give 4831; said 4831 gave; said 4832 took
is "it could with a directory that both can write to" "$(sed -n 's/^T: took //p' "$work/out.4832")" /media
inside 4832 "" take; said 4832 waits; taker=$(began 4832)
inside 4831 "" give 4831; giver=$(began 4831); said 4831 gave
[ "$(began 4831) $(began 4832)" = "$giver $taker" ] || echo "note   something else (rportd?) restarted an instance meanwhile: run this again if anything is WRONG next"
for way in abstract /tmp /dev/shm; do
  yes "both try it with $way" [ "$(grep -hE '^T: (waits|tries) ' "$work"/out.483[12] | grep -cE " $way( |$)")" = 2 ]
done
say ok "all ways: $(sed -n 's/^T: tries //p' "$work/out.4831")"
is "it can't" "$(sed -n 's/^T: gave //p' "$work/out.4831")" nothing
yes "the other one gets nothing" not grep -q took "$work/out.4832"
rm "/run/systemd/system/$name@4831.service.d/zz-test.conf"; systemctl daemon-reload
said=$(restart 4831) got=$(guacd 4831)
[ "$said/$got" = ok/guacd ] || [ "$said" = no ] && say ok "the answer is $said, and $got is at the port" || say WRONG "the answer is $said, but $got is at the port"
drop; restart 4832 >/dev/null

echo "--- the answer is no if something else is at the port, or if in doubt"
stop 4831
other=nobody
for who in $name-4832 $other; do
  runuser -u $who -- python3 "$work/t.py" serve 127.0.0.1 4831 stolen 2>/dev/null & thief=$!
  sleep 1; ss -Hltn "sport = :4831" | grep -q . || say WRONG "the test itself doesn't work"
  is "a program of $who on the machine" "$(restart 4831)" no
  pkill -KILL -P $thief 2>/dev/null; kill $thief 2>/dev/null; wait $thief 2>/dev/null
done
is "and ok when it is gone" "$(restart 4831)/$(guacd 4831)" ok/guacd
if [ -e /etc/systemd/system/$name-net@.service ]; then
  mkdir -p /run/systemd/system/$name-net@4831.service.d
  printf '[Service]\nExecStartPost=systemd-run -q --collect --unit=%s-thief -p NetworkNamespacePath=/run/netns/%s-4831 python3 %s serve 127.0.0.1 4831 stolen\nExecStartPost=sleep 1\n' $name $name "$work/t.py" > /run/systemd/system/$name-net@4831.service.d/zz-test.conf
  systemctl daemon-reload
  is "a program in the new network namespace" "$(restart 4831)" no
  systemctl stop $name-thief.service 2>/dev/null; drop
  inside 4831 "NetworkNamespacePath=" serve 127.0.0.1 4899 x
  is "no network namespace" "$(restart 4831)" no
  drop
fi
mount --bind /dev/null /usr/bin/pgrep; is "pgrep doesn't work" "$(restart 4831)" no; umount /usr/bin/pgrep
is "and ok again" "$(restart 4831)/$(guacd 4831)" ok/guacd

echo "--- memory"
slice=$(systemctl show -P ControlGroup $name.slice 2>/dev/null) rportd=$(pgrep -x rportd | sort | tr '\n' ' ')
limit() { cat "/sys/fs/cgroup$1/memory.max" 2>/dev/null; }
[ -n "$rportd" ] || say SKIP "rportd survives: it doesn't run here"
one=$(limit "$(systemctl show -P ControlGroup $name@4832.service)") all=$([ -z "$slice" ] || limit "$slice")
if [[ ! $one =~ ^[0-9]+$ ]]; then say SKIP "there is no memory limit for an instance here ($one)"; else
  next=$(pid 4832)
  inside 4831 "" eat $((one / 1048576 + 100)); has=$(result 4831 60 | tail -1)
  [ "$(pid 4831)" = 0 ] && [ "${has#has }" -gt 100 ] && say ok "one that takes too much is ended ($has MB)" || say WRONG "one takes too much ($has MB)"
  is "the others go on" "$(pid 4832)" "$next"
fi
if [[ ! $all =~ ^[0-9]+$ ]]; then say SKIP "there is no memory limit for all instances here ($all)"; else
  each=$((one / 1048576 - 60))
  if [ $((each * 3)) -le $((all / 1048576)) ]; then say SKIP "three can't take more than all may"; else
    for p in 4831 4832 4833; do inside $p "" eat $each; done
    sleep 8; ended=0
    for p in 4831 4832 4833; do [ "$(pid $p)" != 0 ] || ended=$((ended + 1)); done
    [ $ended -gt 0 ] && say ok "three that take too much together: $ended ended" || say WRONG "three took more than all may"
    [ "$(cat "/sys/fs/cgroup$slice/memory.current")" -le "$all" ] && say ok "all together are within the limit" || say WRONG "over the limit"
  fi
fi
[ -z "$rportd" ] || is "rportd goes on" "$(pgrep -x rportd | sort | tr '\n' ' ')" "$rportd"
drop; for p in 4831 4832 4833; do is "$p comes back" "$(restart $p)/$(guacd $p)" ok/guacd; done

echo "--- who may connect to guacd, and to rportd's listeners"
is "$api" "$(guacd 4831)" guacd
for u in $other $name-4832; do is "not $u" "$(as $u guacd 4831)" nothing; try shut $u 127.0.0.1 24831; done
echo "--- the memory of other desktops"
for a in 4831 4832; do yes "not readable for $a" not runuser -u $name-$a -- bash -c "exec 3</proc/$(pid 4833)/mem" 2>/dev/null; done
echo "--- restarting"
before=$(pid 4832) next=$(pid 4831)
is "rportd gets a new guacd" "$(restart 4832)" ok
yes "another process" [ "$(pid 4832)" != "$before" -a ! -e "/proc/$before" ]
is "the others go on" "$(pid 4831)" "$next"
group=/sys/fs/cgroup$(systemctl show -P ControlGroup $name@4832.service)
# as from a guacd that was broken into: processes that don't want to go
runuser -u $name-4832 -- python3 -c 'import os, signal, time
time.sleep(3); os.setsid(); signal.signal(signal.SIGTERM, signal.SIG_IGN)
while True:
    try: os.fork() and os._exit(0)
    except OSError: pass' stubborn &
for _ in {1..50}; do ! pgrep -u $name-4832 python3 >/dev/null || break; sleep .1; done
for p in $(pgrep -u $name-4832 python3); do echo "$p" > "$group/cgroup.procs"; done
sleep 5
[ "$(wc -l < "$group/cgroup.procs")" -gt 1 ] || say WRONG "the test itself doesn't work" # pgrep may miss it: its process ID changes all the time
is "nothing is left of a stubborn one" "$(restart 4832)/$(tr '\n' ' ' < "$group/cgroup.procs")" "ok/$(pid 4832) "
for p in 22 4899 "ssh" "4831 4832" "../x" "."; do is "nothing else: $p" "$(restart "$p")" no; done
for u in $name-4831 $other; do is "not $u" "$(as $u ask "$asking" 4832)" ""; done

for how in reload restart "stop start"; do
  echo "--- after the firewall: $how"
  for h in $how; do systemctl "$h" nftables.service || say WRONG "$h"; done
  sleep 1
  is "guacd can be restarted" "$(restart 4831)/$(guacd 4831)" ok/guacd
  try shut $name-4831 127.0.0.1 5432
  try shut $other 127.0.0.1 24831
done
echo "--- the fence can't be loaded"
cp -p "$rules" "$work/good.nft"
for how in reload restart; do
  echo "not a rule" > "$rules"
  systemctl "$how" nftables.service; sleep 2
  yes "$how: the firewall is up" systemctl is-active -q nftables.service
  is "$how: guacd without the fence" "$(pgrep -c -x guacd)" 0
  is "$how: and none can be started" "$(restart 4831)" no
  cp -p "$work/good.nft" "$rules"
  for p in 4831 4832 4833; do is "$how: $p comes back" "$(restart $p)" ok; done
done
echo "--- others are as before"
try open "$api" 127.0.0.1 5432
try open "$api" 1.1.1.1 443
echo "=== $bad wrong, $skipped skipped"
[ $bad = 0 ]
