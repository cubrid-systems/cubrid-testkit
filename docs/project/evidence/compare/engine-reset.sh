# shellcheck shell=bash
# Sourced by shard.sh, shard-clean.sh and selfcheck.sh, after COMPARE_ENV.
#
# ENGINE_TAR, when set, is a tar of $CUBRID as installed, made with
#
#   tar -cf engine.tar -C "$CUBRID" .
#
# and reset_engine, called before each runner, unpacks it over a deleted
# $CUBRID and leaves $CUBRID_DATABASES holding an empty databases.txt and
# nothing else.
#
# Without it a runner starts from what the previous one left in the engine. Each
# runner snapshots $CUBRID when it starts and restores conf and databases from
# that snapshot between cases, so a file the previous runner's last case left
# there -- a cubrid.conf.org, a database, a moved pl_server.jar -- became part of
# the next runner's snapshot. In shard.sh the next runner is always testkit. On
# 2026-12-17 every _03_start_server case under testkit found the
# cubrid.conf.org CTP's last case had left, and took the branch that restores
# from it instead of the one that makes it (evidence/shell-gate-ctp-develop.md).
#
# databases.txt is kept, empty, because the runners differ when it is missing:
# testkit's snapshot creates it (SnapshotScript in
# internal/runner/shellsuite/deploy.go, which says what a missing one breaks)
# and CTP's does not.
#
# Both directories must hold a file named .compare-scratch, which says they are
# this run's to delete. A CUBRID that is somebody's own install has none.
ENGINE_TAR=${ENGINE_TAR:-}
if [ -n "$ENGINE_TAR" ]; then
  [ -r "$ENGINE_TAR" ] || { echo "engine-reset.sh: cannot read ENGINE_TAR=$ENGINE_TAR" >&2; exit 2; }
  for d in "${CUBRID:-}" "${CUBRID_DATABASES:-}"; do
    [ -n "$d" ] && [ -f "$d/.compare-scratch" ] ||
      { echo "engine-reset.sh: ENGINE_TAR is set but '$d' has no .compare-scratch; not deleting it" >&2; exit 2; }
  done
fi

reset_engine() {
  [ -n "$ENGINE_TAR" ] || return 0
  # The markers are never absent for long, so a reset that fails half way leaves
  # directories the next attempt may still clean, rather than ones it refuses as
  # foreign. The second marker is touched again for a CUBRID_DATABASES inside
  # $CUBRID, which the rm -rf took with it.
  rm -rf "$CUBRID" && mkdir -p "$CUBRID" && touch "$CUBRID/.compare-scratch" &&
    tar -xf "$ENGINE_TAR" -C "$CUBRID" && [ -x "$CUBRID/bin/cub_server" ] &&
    mkdir -p "$CUBRID_DATABASES" && touch "$CUBRID_DATABASES/.compare-scratch" &&
    find "$CUBRID_DATABASES"/ -mindepth 1 -maxdepth 1 ! -name .compare-scratch -exec rm -rf {} + &&
    : > "$CUBRID_DATABASES/databases.txt" ||
    { echo "engine-reset.sh: could not reset the engine from $ENGINE_TAR" >&2; exit 2; }
}
