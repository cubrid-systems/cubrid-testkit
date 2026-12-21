#!/bin/bash
# in-ns-test.sh <wrapper> <scratch> <scratch-under-tmp>
#
# Checks compare/in-ns.sh: each property its header claims, by doing what it
# rules out. <scratch> must be outside the home and outside /tmp; <scratch-under-
# tmp> must be under /tmp, to check the refusals. Run without CUBRID and
# CUBRID_DATABASES in the environment (env -u CUBRID -u CUBRID_DATABASES), since
# the wrapper refuses a caller whose CUBRID differs from the profile's. It writes
# under the two scratch directories and $HOME/.cache, and removes what it made;
# a failing run removes its probe files by their exact names.
#
# Each check prints PASS or FAIL. Every check added for a fix fails on the
# wrapper before that fix (shell-gate-ctp-develop.md section 3).
W=$1; SP=$2; TMPSP=$3
mk() { rm -rf "$1"; mkdir -p "$1/home"; printf 'export CUBRID=%s\nexport CUBRID_DATABASES=%s\n' "$2" "$3" > "$1/home/.bash_profile"; }
ok() { echo "PASS $*"; }; bad() { echo "FAIL $*"; }
mkdir -p "$SP"
cat > "$SP/probe.py" <<'PY'
import os, subprocess, time
print("pid", os.getpid())
subprocess.run(["bash", "-c", "sleep 1 & exit 0"])
time.sleep(3)
z = []
for d in os.listdir("/proc"):
    if d.isdigit():
        try:
            st = open(f"/proc/{d}/stat").read()
        except OSError:
            continue
        name = st[st.index("(")+1:st.rindex(")")]
        state = st[st.rindex(")")+2]
        if state == "Z":
            z.append(f"{d}:{name}")
print("zombies", z or "none")
PY

G1=$SP/g1; mk $G1 $G1/CUBRID $G1/databases
out=$(GATE=$G1 $W bash -c 'echo "$HOME"; hostname -I; touch "$HOME/../w" && echo gate-rw; touch "$0/.ns-probe" 2>/dev/null && echo HOME-RW || echo home-ro' "$HOME")
echo "$out" | grep -q "^$G1/home$" && ok "HOME is the gate's" || bad "HOME: $out"
echo "$out" | grep -q "192.0.2.1" && ok "hostname -I has 192.0.2.1" || bad "hostname -I: $out"
echo "$out" | grep -q gate-rw && ok "gate writable (outside home)" || bad "gate rw: $out"
echo "$out" | grep -q home-ro && ok "home read-only" || bad "home: $out"
rm -f $G1/w

G2=$HOME/.cache/ns-gate-test2; mk $G2 $G2/CUBRID $G2/databases
out=$(GATE=$G2 $W bash -c 'touch "$HOME/../w" && echo gate-rw; touch "$0/.ns-probe" 2>/dev/null && echo HOME-RW || echo home-ro; touch /tmp/t && echo tmp-rw' "$HOME")
[ "$out" = "gate-rw
home-ro
tmp-rw" ] && ok "gate inside home: gate rw, home ro, /tmp rw" || bad "gate inside home: $out"
[ -e $G2/tmp/t ] && ok "gate inside home: /tmp is GATE/tmp" || bad "gate inside home: no $G2/tmp/t"

# the start directory is seen through the mounts: a cwd in the home outside the gate stays read-only
mkdir -p $HOME/.cache/ns-cwd-test
out=$(cd $HOME/.cache/ns-cwd-test && GATE=$G2 $W bash -c 'touch ./x 2>/dev/null && echo CWD-RW || echo cwd-ro')
[ "$out" = cwd-ro ] && ok "cwd in home is read-only" || bad "cwd: $out"
ls $HOME/.cache/ns-cwd-test/x 2>/dev/null && bad "file written through cwd"
rm -rf $HOME/.cache/ns-cwd-test $G2

GATE=$HOME $W true 2>/dev/null; [ $? = 2 ] && ok "GATE=HOME refused" || bad "GATE=HOME"
GATE=$(dirname $HOME) $W true 2>/dev/null; [ $? = 2 ] && ok "GATE holding HOME refused" || bad "GATE holds HOME"

G3=$SP/g3; mk $G3 $HOME/CUBRID $G3/databases; GATE=$G3 $W true 2>/dev/null; [ $? = 97 ] && ok "profile CUBRID outside refused" || bad "outside"
G4=$SP/g4; mk $G4 $G4/CUBRID ""; GATE=$G4 $W true 2>/dev/null; [ $? = 97 ] && ok "empty CUBRID_DATABASES refused" || bad "empty"
G5=$SP/g5; mk $G5 $G5/../escape $G5/databases; GATE=$G5 $W true 2>/dev/null; [ $? = 97 ] && ok "CUBRID=GATE/.. refused" || bad "dotdot"

CUBRID=$G1/CUBRID CUBRID_DATABASES=$G1/databases GATE=$G1 $W true; [ $? = 0 ] && ok "caller env matching the profile accepted" || bad "matching caller"
CUBRID=$G1/CUBRID/ CUBRID_DATABASES=$G1/databases GATE=$G1 $W true; [ $? = 0 ] && ok "caller env with a trailing slash accepted" || bad "trailing slash"
CUBRID=$G1/OTHER CUBRID_DATABASES=$G1/databases GATE=$G1 $W true 2>/dev/null; [ $? = 97 ] && ok "caller env differing from the profile refused" || bad "differing caller"

out=$(GATE=$G1 $W python3 -I $SP/probe.py | tail -1); [ "$out" = "zombies none" ] && ok "no zombie" || bad "zombie: $out"
GATE=$G1 $W bash -c 'exit 7'; [ $? = 7 ] && ok "exit code passes through" || bad "exit code"
env -u GATE $W true 2>/dev/null; [ $? != 0 ] && ok "no GATE refused" || bad "no GATE"

# /tmp and /dev/shm of its own
GT=$TMPSP/gt; mk $GT $GT/CUBRID $GT/databases
GATE=$GT $W true 2>/dev/null; [ $? = 2 ] && ok "GATE under /tmp refused" || bad "GATE under /tmp"
rm -rf $GT
(cd "$TMPSP" && GATE=$G1 $W true 2>/dev/null); [ $? = 2 ] && ok "cwd under /tmp refused" || bad "cwd under /tmp"
# Names no other program uses (never CUBRID<n>: that is a live master's socket), so a
# failing run can remove exactly these from the machine and nothing else.
probe=nsprobe-$$ sock=nsprobe-sock-$$
trap 'rm -f "/tmp/$probe" "/tmp/$sock" "/dev/shm/$probe"' EXIT
out=$(GATE=$G1 $W bash -c "ls -A /tmp | wc -l; touch /tmp/$probe; python3 -I -c 'import socket; s=socket.socket(socket.AF_UNIX); s.bind(\"/tmp/$sock\")'; ls -A /tmp | sort | tr '\n' ' '")
[ "$out" = "0
$probe $sock " ] && ok "/tmp starts empty and takes the case's files" || bad "/tmp inside: $out"
[ -e $G1/tmp/$probe ] && [ -S $G1/tmp/$sock ] && ok "/tmp is GATE/tmp" || bad "GATE/tmp: $(ls -A $G1/tmp)"
[ ! -e /tmp/$probe ] && [ ! -e /tmp/$sock ] && ok "machine /tmp untouched" || bad "machine /tmp written"
out=$(GATE=$G1 $W bash -c 'ls -A /tmp | wc -l'); [ "$out" = 0 ] && ok "next invocation starts with an empty /tmp" || bad "leftover /tmp: $out"
out=$(GATE=$G1 $W bash -c "stat -f -c %T /dev/shm; ls -A /dev/shm | wc -l; touch /dev/shm/$probe && echo shm-rw")
[ "$out" = "tmpfs
0
shm-rw" ] && ok "/dev/shm is an empty tmpfs of its own" || bad "/dev/shm: $out"
[ ! -e /dev/shm/$probe ] && ok "machine /dev/shm untouched" || bad "machine /dev/shm written"

# the runner is the user, inside: selection by user works on the run's own processes and memory
out=$(GATE=$G1 $W bash -c 'id -un; whoami; sleep 20 & sp=$!; ps -u $USER -o comm= | sort -u | tr "\n" " "; echo; kill $sp')
[ "$(echo "$out" | sed -n 1p)" = "$USER" ] && [ "$(echo "$out" | sed -n 2p)" = "$USER" ] && ok "id -un and whoami are \$USER" || bad "user: $out"
echo "$out" | sed -n 3p | grep -qw sleep && ok "ps -u \$USER sees the run's processes" || bad "ps -u: $out"
n_in=$(echo "$out" | sed -n 3p | wc -w); n_host=$(ps -u $USER -o comm= | sort -u | wc -l)
[ "$n_in" -lt 10 ] && [ "$n_host" -gt "$n_in" ] && ok "ps -u \$USER sees only the run ($n_in names inside, $n_host on the machine)" || bad "ps -u scope: $n_in vs $n_host"
before=$(ipcs -m | wc -l)
out=$(GATE=$G1 $W bash -c 'ipcmk -M 4096 >/dev/null; echo $(ipcs -m | grep -c $USER); ipcs -m | grep $USER | awk "{print \$2}" | xargs -i ipcrm -m {}; echo $(ipcs -m | grep -c $USER)')
[ "$out" = "1
0" ] && ok "ipcs | grep \$USER selects and removes the run's segment" || bad "ipcs: $out"
[ "$(ipcs -m | wc -l)" = "$before" ] && ok "machine's shared memory untouched" || bad "machine ipcs changed"
GATE=$G1 $W bash -c 'kill -9 1; kill -TERM 1; sleep 0.3; exit 5' 2>/dev/null; [ $? = 5 ] && ok "a kill of PID 1 from inside does not end the run" || bad "PID 1 killed"
touch $G1/unreadable; chmod 000 $G1/unreadable
GATE=$G1 $W cat $G1/unreadable 2>/dev/null; [ $? != 0 ] && ok "a file its owner made unreadable stays unreadable" || bad "unreadable file was read"
rm -f $G1/unreadable
GATE=$G1 $W mount -t tmpfs x $G1/home 2>/dev/null; [ $? != 0 ] && ok "no capability left for the runner (mount refused)" || bad "runner can mount"


# --- the review of 2026-12-17
Wabs=$(cd "$(dirname "$W")" && pwd -P)/$(basename "$W")
out=$(GATE=$G1 $W bash -c 'tr "\0" " " < /proc/1/cmdline')
[ "$out" = "bash /dev/fd/3 " ] && ok "PID 1's command line is bash /dev/fd/3" || bad "PID 1 cmdline: $out"
out=$(TMPDIR=$TMPSP GATE=$G1 $W bash -c 'echo ${TMPDIR-unset}; mktemp >/dev/null && echo mk-ok')
[ "$out" = "unset
mk-ok" ] && ok "TMPDIR is unset inside and mktemp works" || bad "TMPDIR: $out"
GATE=$G1 $W cat $TMPSP/nsgate/probe.py >/dev/null 2>&1; [ $? = 2 ] && ok "an argument under /tmp refused" || bad "argument under /tmp"
ln -s $G1 $TMPSP/nslnk-$$
(cd $TMPSP/nslnk-$$ && GATE=$G1 $W true 2>/dev/null); [ $? = 2 ] && ok "a logical cwd under /tmp refused" || bad "logical cwd under /tmp"
rm -f $TMPSP/nslnk-$$
TESTKIT_CONTAIN=1 GATE=$G1 $W true 2>/dev/null; [ $? = 2 ] && ok "TESTKIT_CONTAIN refused" || bad "TESTKIT_CONTAIN"
mkdir -p $SP/fakebin; printf '#!/bin/sh\necho "Usage: unshare [options]"\n' > $SP/fakebin/unshare; chmod +x $SP/fakebin/unshare
PATH=$SP/fakebin:$PATH GATE=$G1 $W true 2>/dev/null; [ $? = 96 ] && ok "an unshare without --map-user refused" || bad "old unshare"
rm -rf $SP/fakebin
out=$(setsid -w bash -c 'trap "echo ESCAPED" USR1; GATE=$1 "$2" bash -c "kill -USR1 0; sleep 0.3"; echo "rc=$?"' _ $G1 $W 2>/dev/null)
[ "$out" = "rc=138" ] && ok "kill 0 inside reaches nothing outside" || bad "kill 0: $out"
GATE=$G1 $W sleep 31.71 & wp=$!; sleep 1.5; n1=$(pgrep -c -x -f 'sleep 31.71'); kill -9 $wp; sleep 1.5; n2=$(pgrep -c -x -f 'sleep 31.71')
[ "$n1" = 1 ] && [ "$n2" = 0 ] && ok "killing the wrapper ends the namespace" || bad "kill-child: before $n1 after $n2"
wait $wp 2>/dev/null
GATE=$G1 $W 2>/dev/null; [ $? = 2 ] && ok "an empty command refused" || bad "empty command"
# The shell's own status: awk reading /proc/self would report awk's, and gawk
# ignores SIGPIPE itself.
out=$(GATE=$G1 $W bash -c 'grep SigIgn /proc/$$/status')
[ "$out" = "SigIgn:	0000000000000000" ] && ok "the runner starts with no signal ignored" || bad "runner SigIgn: $out"
out=$(bash -c 'trap "" INT HUP; GATE=$1 "$2" bash -c "grep SigIgn /proc/\$\$/status" & wait' _ $G1 $W)
[ "$out" = "SigIgn:	0000000000000000" ] && ok "nor when the caller ignores some and runs it in the background" || bad "inherited SigIgn: $out"
for sig in TERM INT HUP; do
  set -m; GATE=$G1 $W sleep 31.72 & wp=$!; set +m
  sleep 1.5; n1=$(pgrep -c -x -f 'sleep 31.72'); kill -s $sig $wp; wait $wp 2>/dev/null; rc=$?; sleep 1; n2=$(pgrep -c -x -f 'sleep 31.72')
  want=$((128 + $(kill -l $sig)))
  [ "$n1" = 1 ] && [ "$n2" = 0 ] && [ "$rc" = "$want" ] && ok "SIG$sig to the wrapper ends the run and the wrapper ($rc)" || bad "SIG$sig: before $n1 after $n2 rc $rc want $want"
done
G6=$SP/g6; mk $G6 $HOME/CUBRID $G6/databases; mkdir -p $G6/tmp; touch $G6/tmp/keep
GATE=$G6 $W true 2>/dev/null; [ $? = 97 ] && [ -e $G6/tmp/keep ] && ok "a refused GATE keeps its tmp" || bad "refused GATE lost tmp"
rm -rf $G6

[ -e $HOME/.ns-probe ] && bad "probe left in home" || ok "home untouched"
rm -rf $G1 $G3 $G4 $G5
