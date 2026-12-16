package shellsuite

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/cubrid-systems/cubrid-testkit/internal/exec"
)

// monitorPoll is how often a worker is checked. CTP used three seconds, which is
// fine for a timeout measured in minutes and cheap enough to leave alone.
const monitorPoll = 3 * time.Second

// Monitor stops a case that has run too long.
//
// It does not cancel the command. Cancelling would close the channel and leave
// whatever the case started still running on the far machine -- a cub_server
// holding a port, a csql holding a lock -- and the next case would fail for
// reasons that have nothing to do with it. Instead the monitor kills the
// processes the case is waiting on, over its own connection, and the case's
// command returns on its own because there is nothing left to wait for.
//
// That is why a Monitor needs a channel of its own: the worker's is busy being
// the case.
type Monitor struct {
	Worker  *Worker
	Channel exec.Channel

	// Timeout is per case. Zero or negative disables the monitor, which is what a
	// missing testcase_timeout_in_secs meant.
	Timeout time.Duration

	// Local matches the worker's setting, so the kill has the same reach.
	Local bool

	// Contained matches the worker's setting for the same reason.
	Contained bool

	// EscalateAfter overrides the default grace period before a case that the
	// sweep did not free is ended outright. Negative turns it off.
	EscalateAfter time.Duration
}

// Watch polls until the context ends.
func (m *Monitor) Watch(ctx context.Context) {
	if m.Timeout <= 0 {
		return
	}
	ticker := time.NewTicker(monitorPoll)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.check(ctx)
		}
	}
}

func (m *Monitor) check(ctx context.Context) {
	since, c := m.Worker.runningSince()
	if since.IsZero() {
		return
	}
	elapsed := time.Since(since)
	if elapsed < m.Timeout {
		return
	}

	// Mark first. The kill makes the worker's command return, and if the flag
	// arrived afterwards the case could be recorded as a pass on its way out.
	first, cleaned, ok := m.Worker.timeOut(since)
	if !ok {
		return // the case ended after the start time was read
	}
	if !cleaned {
		m.resolve(ctx, since, c, elapsed, first)
	}

	// Never on the pass that first detected the timeout: the sweep is owed at
	// least one poll interval to do what it is there for. On later passes it
	// runs whether the cleanup has succeeded or keeps failing -- a cleanup that
	// fails for ever is the case it exists for.
	if !first {
		m.escalate(c.Path, elapsed)
	}
}

// resetFailed starts what a sweep that could not run reports, and is how a
// failed cleanup is told from one that ran (CTP's RESET_PROCESS_FAIL_PREFIX).
const resetFailed = "fail to reset processes:"

// monitorCallLimit bounds each script the monitor runs. A sweep stuck on a
// server that will not stop would otherwise hold the monitor, and with it the
// escalation that exists for a stuck case. CTP bounds its monitor's SSH reads
// at the same 600 seconds (ShellHelper.applySecondaryReadTimeout, #771).
const monitorCallLimit = 600 * time.Second

// resolve is CTP's TestMonitor.resolveTimeout as of CUBRIDQA-1402 and
// CUBRIDQA-1599 (cubrid-testtools #771, #780): kill the case, then sweep, and
// report the timeout once.
//
// Before those, CTP swept and reported on every pass for as long as the case
// kept running -- its feedback carried one entry every three seconds -- and
// this did the same. Now the sweep is repeated only while it fails.
//
// It holds the worker's cleanup lock throughout. Killing the case first frees
// the worker before the sweep has run, and the worker would otherwise start
// the next case under it. CTP has the same order and no such lock.
func (m *Monitor) resolve(ctx context.Context, since time.Time, c Case, elapsed time.Duration, first bool) {
	m.Worker.cleanup.Lock()
	defer m.Worker.cleanup.Unlock()

	limit, actual := int(m.Timeout.Seconds()), int(elapsed.Seconds())
	if first {
		m.log(fmt.Sprintf("[RESOLVE] %d timeout detected (actual: %d seconds) for %s, cleaning up processes...",
			limit, actual, c.Path))
	}

	// The case first: otherwise it can start again what the sweep stops.
	killed := ""
	if res, err := m.run(ctx, KillCaseScript(c.Dir, c.Script, m.Contained)); err != nil {
		killed = "fail to kill testcase process tree: " + err.Error()
	} else {
		killed = strings.TrimRight(res.Output(), "\n")
	}
	if ctx.Err() != nil {
		return // the run is ending, and its result directory with it
	}
	m.log("[RESOLVE] " + killed)

	// The sweep's exit status is its last line's, a diagnostic; only a sweep
	// that could not run has failed, as in CTP's resetProcess.
	cleaned := ""
	if res, err := m.run(ctx, KillScript(m.Local, m.Contained)); err != nil {
		cleaned = resetFailed + " " + err.Error()
	} else {
		cleaned = res.Output()
	}
	if ctx.Err() != nil {
		return
	}
	// Blank output is a failure too: a channel that has stopped answering can
	// return nothing, and nothing is no evidence that anything was killed.
	if strings.TrimSpace(cleaned) == "" || strings.HasPrefix(cleaned, resetFailed) {
		m.log("[RESOLVE] process cleanup failed, will retry next cycle: " + cleaned)
		return
	}
	m.Worker.markCleanedUp(since)

	action := fmt.Sprintf("[RESOLVE] %d + timeout (actual: %d seconds)\nCLEAN PROCESSES: \n%s",
		limit, actual, cleaned)
	m.Worker.Report.CaseMonitor(c.Path, action, m.Worker.envIdentify())
}

// run runs one of the monitor's scripts within monitorCallLimit. Its exit
// status is not a failure: neither script ends on a line that means one.
func (m *Monitor) run(ctx context.Context, script string) (exec.Result, error) {
	ctx, cancel := context.WithTimeout(ctx, monitorCallLimit)
	defer cancel()
	return probeIn(ctx, m.Channel, script)
}

// log appends a line to monitor_<envId>.log, where CTP's monitor writes.
func (m *Monitor) log(line string) {
	if err := m.Worker.Sink.Monitor(m.Worker.EnvID, line); err != nil {
		fmt.Printf("[ERROR] cannot write the monitor log for %s: %v\n", m.Worker.EnvID, err)
	}
}

// EscalateAfter is how long the monitor waits, after it resolved a timeout,
// before it ends the case outright. Zero takes this default; negative disables
// escalation.
//
// Until CUBRIDQA-1599 CTP had nothing of the kind: resolveTimeout swept, marked
// the case failed, and trusted the case's own command to return once what it
// was waiting on was dead. That held until a sweep missed the thing being
// waited on, and then the worker blocked for ever -- one case in 3,452 did, and
// ADR-013 cannot judge a run that does not finish. CTP now kills the case's
// process tree, which resolve does too, and as a last resort ends the case's
// SSH read 300 seconds after its timeout (CUBRIDQA-1402). This is the last
// resort here: earlier than CTP's, and by killing the case's process group
// rather than by closing a connection.
const EscalateAfter = 2 * time.Minute

// escalate ends a case that the sweep has not freed.
//
// The grace period is measured from the pass that detected the timeout rather
// than from the timeout itself, because a sweep that is going to work generally
// works at once, and this way the number means what it says: how long the case
// is given after somebody tried to stop it. It is never reached on that pass,
// however short the grace: a sweep that has not been given one poll interval
// has not been given a chance. A later pass may have just retried a failed
// sweep; the grace is still counted from the first.
func (m *Monitor) escalate(name string, elapsed time.Duration) {
	grace := m.EscalateAfter
	if grace == 0 {
		grace = EscalateAfter
	}
	if grace < 0 {
		return
	}
	resolved, abort := m.Worker.resolvedAt()
	if resolved.IsZero() || abort == nil {
		return
	}
	waited := time.Since(resolved)
	if waited < grace {
		return
	}

	// Cancelling the case's context kills its process group, so what the sweep
	// could not name dies with the shell that started it.
	abort()
	m.Worker.Report.CaseMonitor(name, fmt.Sprintf(
		"[ABANDON] the case did not end %d seconds after it was resolved (actual: %d seconds); its process group was killed",
		int(waited.Seconds()), int(elapsed.Seconds())), m.Worker.envIdentify())
}
