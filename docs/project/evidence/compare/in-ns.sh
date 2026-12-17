#!/bin/bash
# The namespace each runner runs in: shard.sh's WRAP.
#
#   GATE=<run dir> in-ns.sh <runner command...>
#
# GATE is the run's own directory. The engine and the databases are under it,
# and GATE/home/.bash_profile is the profile both runners will read: it sets
# CUBRID and CUBRID_DATABASES to paths inside GATE. The corpus has to be
# writable, because the cases write beside themselves: under GATE, or anywhere
# outside the home and /tmp.
#
# Each line below is here because a run went wrong without it, unless it says
# otherwise; shell-gate-ctp-develop.md section 3 has the runs.
#
#   - PID, IPC and mount namespaces of its own. Both runners clean up between
#     cases by name -- every process of the user whose name holds cub, broker
#     or csql, then the user's shared memory -- and outside a namespace that is
#     everyone's work (regression-shell.md section 1). Inside, it is the run's
#     own processes and memory only.
#   - The runner runs as the user's own uid, in a user namespace nested in the
#     one that does the mounts, and without capabilities. Mapped to root, as the
#     mounts need and as testkit's contained mode leaves it, the runner is not
#     $USER: `ps -u $USER` and `ipcs | grep $USER` select nothing, so of the
#     runners' cleanup between cases only `cubrid service stop` acts
#     (smoke-217.md section 3), the cases that select by user agree about
#     nothing and some pass without testing anything, and root reads what a
#     case made unreadable (shell-gate-ctp-develop.md section 3-6). $USER itself
#     is never changed. PID 1 stays out of the cleanup's reach: the kernel drops
#     SIGKILL, and any signal PID 1 has no handler for, sent to it from inside
#     its own namespace.
#   - A network namespace of its own, so cub_master and the brokers do not
#     compete for ports with the rest of the machine (beyond-axis.md B-T2, which
#     counted 47 listening sockets against 0). lo comes up, and a dummy
#     interface gets 192.0.2.1: a new namespace has only lo, `hostname -I`
#     leaves lo out, and 102 case scripts call `hostname -I` (corpus
#     3c285e0e7) -- with an empty answer they fail the same way on both
#     runners and agree about nothing.
#     The address is the one contained slots use (internal/contain/slot.go).
#   - A /tmp of its own. cub_master's socket is /tmp/CUBRID<port>, and a master
#     that starts unlinks whatever is there (src/connection/tcp.c), so with the
#     machine's /tmp every case that starts a server would take over the socket
#     of any other master on the shipped port; and CTP's .localexec scripts and
#     the JVM's hsperfdata were left on the machine. Contained slots keep the
#     machine's /tmp and move only the socket, with CUBRID_TMP; here both
#     runners run uncontained, and a variable would be one more thing the cases
#     see differently from a QA machine. Each invocation starts from an emptied
#     GATE/tmp, so neither runner finds what the other left there. Nothing the
#     runner reads -- GATE, the directory this starts in, an argument -- can
#     therefore be under /tmp, and TMPDIR is unset inside.
#   - A /dev/shm of its own, as contained slots have: POSIX shared memory is a
#     file there, which the IPC namespace does not separate. A precaution: no
#     run has left anything in the machine's.
#   - bash as /bin/sh, because the corpus and CTP's plug-ins are bash.
#   - HOME is GATE/home. Both runners source ~/.bash_profile in front of every
#     script, as CTP does. Left at the user's home, that profile set CUBRID to
#     the user's own install, and the runners' snapshot, their restore between
#     cases (rm -rf $CUBRID/conf/* and the rest) and every case ran against it:
#     on 2026-12-17 a sample run rewrote a test host's ~/CUBRID.
#   - The real home read-only, and only GATE writable under it, so anything that
#     still reaches the home fails instead of changing it. GATE cannot be the
#     home or hold it.
#   - The profile's CUBRID and CUBRID_DATABASES have to be inside GATE, and the
#     same as the caller's when the caller has them, since shard.sh resets the
#     caller's. Anything else stops the run before it starts.
#   - PID 1 leads a session of its own, so that a case's `kill 0` reaches the
#     namespace's processes and none outside it. Not from a run: the review of
#     this wrapper sent a signal to process group 0 from inside and reached the
#     shell that had started it. Out of the caller's process group, the runner
#     no longer hears a Ctrl-C or a SIGTERM meant for it, so the wrapper takes
#     them (INT, TERM, HUP): it kills unshare, unshare's death kills PID 1
#     (--kill-child), and the namespace with it; then the wrapper ends on the
#     same signal, so a loop that ran it stops as well. A SIGKILL to the wrapper
#     reaches unshare through its parent-death signal.
#   - A shell stays PID 1, and its command line is `bash /dev/fd/3`; see the
#     notes in the first stage. From the review too.
#   - TESTKIT_CONTAIN=1 is refused, also not from a run: testkit would map
#     itself to root inside, and CTP would not.
set -u

# The first stage: PID 1 of the new namespaces, still mapped to root. The whole
# stage is one compound command, so bash has read all of it before it runs any
# of it, and a change to this file during a run cannot reach a running PID 1.
if [ "${IN_NS_STAGE:-}" = init ] && [ $$ -eq 1 ]; then
  set -e
  exec 3<&-
  gate=$IN_NS_GATE real_home=$IN_NS_HOME want=$IN_NS_WANT uid=$IN_NS_UID gid=$IN_NS_GID
  # The runner's command comes in the environment rather than in argv. Cases
  # select processes by their whole command line (`ps -ef | grep ...`), and
  # PID 1 is one of the processes they see: its command line is kept to
  # `bash /dev/fd/3`, not even this file's path, which may hold such a word.
  eval "set -- $IN_NS_ARGV"
  unset IN_NS_STAGE IN_NS_GATE IN_NS_HOME IN_NS_WANT IN_NS_UID IN_NS_GID IN_NS_ARGV
  mount --bind /bin/bash /bin/sh
  ip link set lo up
  ip link add tkslot0 type dummy && ip addr add 192.0.2.1/24 dev tkslot0 && ip link set tkslot0 up ||
    { echo "in-ns.sh: cannot give the namespace an address; the cases that read hostname -I would agree about nothing" >&2; exit 98; }
  mount --bind "$real_home" "$real_home"
  mount -o remount,bind,ro "$real_home"
  case "$gate/" in
    "$real_home"/*) mount --bind "$gate" "$gate"; mount -o remount,bind,rw "$gate" ;;
  esac
  # The directory this started in, seen through the mounts above rather than
  # around them.
  cd "$PWD"
  export HOME=$gate/home
  seen=$(bash -c ". ~/.bash_profile >/dev/null 2>&1; echo \"\$CUBRID|\$CUBRID_DATABASES\"")
  for v in "${seen%%|*}" "${seen#*|}"; do
    case "$(readlink -m "$v")/" in
      "$gate"/?*) ;;
      *) echo "in-ns.sh: refusing to run: the profile under HOME=$HOME gives CUBRID|CUBRID_DATABASES=$seen, not inside $gate" >&2; exit 97 ;;
    esac
  done
  canon() { echo "$(readlink -m "${1%%|*}")|$(readlink -m "${1#*|}")"; }
  if [ "$want" != "|" ] && [ "$(canon "$want")" != "$(canon "$seen")" ]; then
    echo "in-ns.sh: refusing to run: the profile gives CUBRID|CUBRID_DATABASES=$seen and the caller $want" >&2; exit 97
  fi
  # Only now, with GATE shown to be this run's, is anything in it deleted.
  rm -rf "$gate/tmp"
  mkdir -m 1777 "$gate/tmp"
  mount --bind "$gate/tmp" /tmp
  mount -t tmpfs -o mode=1777 shm /dev/shm
  unset TMPDIR
  # Not exec. This shell is PID 1 of the namespace, and PID 1 inherits every
  # orphan: cub_server is one once it daemonizes. A shell reaps them. testkit
  # put here by exec does not -- it reaps only when it made the namespace
  # itself (contain.Init) -- so the server stays a zombie, and `cubrid server
  # stop` waits in cub_commdb, polling kill(pid, 0), until the case times out:
  # smoke-217.md section 4, and again on 2026-12-17, when every server stop
  # under testkit hung for the full 1200 seconds. The exit keeps bash from
  # turning its last command into an exec.
  # env --default-signal: the runner starts with no signal ignored, whatever
  # the caller ignored. bash cannot undo an ignore it inherited, and a driver
  # that put this in the background would have made every case's `kill -s 2`
  # do nothing, on both runners alike.
  unshare --user --map-user="$uid" --map-group="$gid" -- env --default-signal "$@"
  exit $?
fi

GATE=${GATE:?set GATE to the run directory}
GATE=$(cd "$GATE" && pwd -P) || exit 2
real_home=$(cd "$HOME" && pwd -P) || exit 2
self=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)/$(basename "${BASH_SOURCE[0]}")
case "$real_home/" in
  "$GATE"/*) echo "in-ns.sh: GATE=$GATE is the home or holds it" >&2; exit 2 ;;
esac
[ $# -gt 0 ] || { echo "usage: GATE=<run dir> in-ns.sh <runner command...>" >&2; exit 2; }
unshare --help 2>/dev/null | grep -q -- '--map-user' ||
  { echo "in-ns.sh: this unshare has no --map-user (2.41 has it; Rocky 8's 2.32.1 does not)" >&2; exit 96; }
if [ "${TESTKIT_CONTAIN:-}" = 1 ] || [ "${TESTKIT_CONTAINED:-}" = 1 ]; then
  echo "in-ns.sh: TESTKIT_CONTAIN=1; testkit would run as root inside and CTP would not" >&2; exit 2
fi
under_tmp() { case "$1/" in /tmp/*|/dev/shm/*) return 0 ;; esac; return 1; }
for d in "$GATE" "$(pwd -P)" "$PWD"; do
  under_tmp "$d" && { echo "in-ns.sh: $d is under /tmp or /dev/shm, which the namespace replaces" >&2; exit 2; }
done
for a in "$@"; do
  case $a in
    /*) under_tmp "$a" || under_tmp "$(readlink -m "$a")" &&
          { echo "in-ns.sh: $a is under /tmp or /dev/shm, which the namespace replaces" >&2; exit 2; } ;;
  esac
done
[ -r "$GATE/home/.bash_profile" ] || { echo "in-ns.sh: no $GATE/home/.bash_profile" >&2; exit 2; }
IN_NS_ARGV=$(printf '%q ' "$@")
IN_NS_UID=$(id -u) && IN_NS_GID=$(id -g) || exit 2
export IN_NS_STAGE=init IN_NS_GATE=$GATE IN_NS_HOME=$real_home IN_NS_ARGV IN_NS_UID IN_NS_GID \
  IN_NS_WANT="${CUBRID:-}|${CUBRID_DATABASES:-}"
# In the background so that the traps below can run while it does, and with job
# control on while it starts: without it bash starts a background command with
# SIGINT and SIGQUIT ignored, the runner and every case would inherit that, and
# a case's `kill -s 2` would do nothing. setpriv makes unshare die with this
# shell, which nothing can trap a SIGKILL for.
set -m
setpriv --pdeathsig KILL -- unshare --kill-child --map-root-user --mount --pid --ipc --net --fork --mount-proc \
  setsid bash /dev/fd/3 3<"$self" &
up=$!
set +m
got=
# shellcheck disable=SC2064 # $s and $up are meant to be fixed now
for s in INT TERM HUP; do trap "got=$s; kill -KILL $up 2>/dev/null" "$s"; done
while :; do
  wait "$up" 2>/dev/null; rc=$?
  kill -0 "$up" 2>/dev/null || break
done
trap - INT TERM HUP
if [ -n "$got" ]; then kill -s "$got" $$; fi
exit "$rc"
