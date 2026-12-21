package cms

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"time"

	"github.com/MoeForge/moejs"
)

/* The limits of the code agents write. It runs inside the site's process, so
a file that loops or eats memory would take the site down with it: each run
has a time and a memory limit, and only a few run at once, which bounds the
sum. */

// vmLimit bounds one run in a runtime.
type vmLimit struct {
	memory int64
	time   time.Duration
}

var (
	// dataLimit is for a file's data().
	dataLimit = vmLimit{memory: 32 << 20, time: 2 * time.Second}
	// renderLimit is for a page's render, the host's server bundle included;
	// past it Inertia renders in the browser. A real page takes 3 MB.
	renderLimit = vmLimit{memory: 64 << 20, time: 2 * time.Second}
)

// vmRuns is how many run at once, and how many idle runtimes are kept.
var vmRuns = min(runtime.GOMAXPROCS(0), 4)

var vmSlots = make(chan struct{}, vmRuns)

// errVMLimit is a run that was stopped at its limit.
var errVMLimit = errors.New("stopped at its limit")

// vmRest is how long a page stopped at its limit is not rendered on the
// server: each try would hold a slot for the whole time limit, and a few
// visitors of one such page would stall the renders of all the others.
const vmRest = 30 * time.Second

// runVM runs fn, which runs JavaScript in rt, within the limit's time once a
// slot is free. After an error rt may hold half a run: drop it.
func runVM(ctx context.Context, rt *moejs.Runtime, limit vmLimit, fn func() error) error {
	select {
	case vmSlots <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-vmSlots }()
	late := fmt.Errorf("%w: took more than %s", errVMLimit, limit.time)
	stop := time.AfterFunc(limit.time, func() { rt.Interrupt(late) })
	err := fn()
	if !stop.Stop() && err == nil {
		// The interrupt waits in rt for its next run.
		err = late
	}
	switch {
	case errors.Is(err, moejs.ErrMemoryLimit):
		return fmt.Errorf("%w: used more than %d MB of memory", errVMLimit, limit.memory>>20)
	case errors.Is(err, late):
		return late
	}

	return err
}
