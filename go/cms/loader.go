package cms

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"sync/atomic"

	"go.laravel.com/db"
)

/* Per-request batching. A page's blocks, their fields and repeater rows
resolve on their own goroutines (tasks); a Load parks its task and queues its
keys on the source. When every task of the request is parked or done, the
queued keys go out as one wave: one fetch per source, the sources of a wave
in parallel (one after another inside a transaction, which holds one
connection). A key is fetched once per request, a missing record included;
what a fetched record needs next (a product's category) goes in the next wave. */

// Source is a batched lookup a block's Resolve or a field type reads through
// rc.Load: one fetch per wave of keys, each key fetched once per request.
// fetch returns the records found; a key it leaves out is cached as missing.
//
//	var products = cms.NewSource(func(ctx context.Context, ids []int64) (map[int64]Product, error) {
//		rows, err := model.Query[Product]().WhereIn("id", ids).Get(ctx)
//		...
//	})
type Source[K comparable, V any] struct {
	fetch func(ctx context.Context, keys []K) (map[K]V, error)
}

// NewSource is a source over fetch. Declare it once (a package variable);
// the cache it fills lives in each request.
func NewSource[K comparable, V any](fetch func(ctx context.Context, keys []K) (map[K]V, error)) *Source[K, V] {
	return &Source[K, V]{fetch: fetch}
}

// ErrLoadOutsideResolve is a Load made off the goroutine the cms runs a
// Resolve on (one the resolver started itself, or after Resolve returned).
// Load the keys together with LoadMany instead of from goroutines.
var ErrLoadOutsideResolve = errors.New("cms: Load called off the resolving goroutine; load keys together with LoadMany")

// Load is the record under key, fetched together with every key the
// request's other blocks and fields ask for. ok is false for a missing one.
func (rc *ResolveContext) Load[K comparable, V any](s *Source[K, V], key K) (V, bool, error) {
	found, err := rc.LoadMany(s, []K{key})
	v, ok := found[key]

	return v, ok, err
}

// LoadMany is the records found under keys (a missing key is absent), in
// one wave with the request's other loads.
func (rc *ResolveContext) LoadMany[K comparable, V any](s *Source[K, V], keys []K) (map[K]V, error) {
	b, t := rc.batch, rc.task
	if !t.state.CompareAndSwap(taskRunning, taskLoading) {
		return nil, ErrLoadOutsideResolve
	}
	defer t.state.Store(taskRunning)
	b.mu.Lock()
	st := sourceStateOf(b, s)
	if st.queue(b, keys) {
		w := &waiter{ch: make(chan struct{})}
		b.waiters = append(b.waiters, w)
		b.mu.Unlock()
		b.release()
		if err := b.wait(rc, w); err != nil {
			return nil, err
		}
		b.mu.Lock()
	}
	defer b.mu.Unlock()

	return st.read(keys)
}

// batcher is one request's loads.
type batcher struct {
	ctx context.Context
	mu  sync.Mutex
	// running counts the tasks not parked in a Load or a wait.
	running int
	sources map[any]flusher
	// queued are the sources with keys for the next wave, in queue order.
	queued  []flusher
	waiters []*waiter
	// txMu runs the waves one after another inside a transaction.
	txMu sync.Mutex
}

type waiter struct {
	ch chan struct{}
	// gone is a waiter that left on a cancelled context.
	gone bool
}

// flusher is a source's per-request state, as the wave sees it.
type flusher interface {
	// take is the queued keys, moved out of the queue (under b.mu).
	take() func(ctx context.Context) func()
}

const (
	taskRunning int32 = iota
	taskLoading
	taskDone
)

// task is one goroutine of the request's resolve.
type task struct{ state atomic.Int32 }

func newBatcher(ctx context.Context) (*batcher, *task) {
	return &batcher{ctx: ctx, running: 1, sources: map[any]flusher{}}, &task{}
}

// release parks the calling task; the last one to park runs the wave.
func (b *batcher) release() {
	b.mu.Lock()
	b.running--
	if b.running > 0 || len(b.queued) == 0 {
		b.mu.Unlock()

		return
	}
	queued, waiters := b.queued, b.waiters
	b.queued, b.waiters = nil, nil
	b.mu.Unlock()
	b.runWave(queued, waiters)
}

// acquire unparks the calling task.
func (b *batcher) acquire() {
	b.mu.Lock()
	b.running++
	b.mu.Unlock()
}

// wait parks until the wave wakes w (which unparks the task) or the context ends.
func (b *batcher) wait(ctx context.Context, w *waiter) error {
	select {
	case <-w.ch:
		return nil
	case <-ctx.Done():
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	select {
	case <-w.ch:
		return nil
	default:
	}
	w.gone = true
	b.running++

	return ctx.Err()
}

// runWave fetches the queued sources, then wakes the waiters.
func (b *batcher) runWave(queued []flusher, waiters []*waiter) {
	fetches := make([]func(context.Context) func(), 0, len(queued))
	b.mu.Lock()
	for _, f := range queued {
		fetches = append(fetches, f.take())
	}
	b.mu.Unlock()
	commits := make([]func(), len(fetches))
	if db.InTransaction(b.ctx) || len(fetches) == 1 {
		b.txMu.Lock()
		for i, fetch := range fetches {
			commits[i] = fetch(b.ctx)
		}
		b.txMu.Unlock()
	} else {
		var wg sync.WaitGroup
		for i, fetch := range fetches {
			wg.Go(func() { commits[i] = fetch(b.ctx) })
		}
		wg.Wait()
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, commit := range commits {
		commit()
	}
	for _, w := range waiters {
		if !w.gone {
			b.running++
			close(w.ch)
		}
	}
}

// sourceState is a source's cache in one request.
type sourceState[K comparable, V any] struct {
	src     *Source[K, V]
	done    map[K]loaded[V]
	pending []K
	queued  map[K]bool
}

type loaded[V any] struct {
	v     V
	found bool
	err   error
}

func sourceStateOf[K comparable, V any](b *batcher, s *Source[K, V]) *sourceState[K, V] {
	if f, ok := b.sources[s]; ok {
		return f.(*sourceState[K, V])
	}
	st := &sourceState[K, V]{src: s, done: map[K]loaded[V]{}, queued: map[K]bool{}}
	b.sources[s] = st

	return st
}

// queue adds the keys not fetched yet; false when every key is fetched.
func (st *sourceState[K, V]) queue(b *batcher, keys []K) bool {
	wait := false
	for _, k := range keys {
		if _, done := st.done[k]; done {
			continue
		}
		wait = true
		if st.queued[k] {
			continue
		}
		if len(st.pending) == 0 {
			b.queued = append(b.queued, st)
		}
		st.queued[k] = true
		st.pending = append(st.pending, k)
	}

	return wait
}

func (st *sourceState[K, V]) take() func(ctx context.Context) func() {
	keys := st.pending
	st.pending = nil

	return func(ctx context.Context) func() {
		found, err := map[K]V(nil), ctx.Err()
		if err == nil {
			found, err = st.fetchSafe(ctx, keys)
		}

		return func() {
			for _, k := range keys {
				delete(st.queued, k)
				if err != nil {
					st.done[k] = loaded[V]{err: err}

					continue
				}
				v, ok := found[k]
				st.done[k] = loaded[V]{v: v, found: ok}
			}
		}
	}
}

func (st *sourceState[K, V]) fetchSafe(ctx context.Context, keys []K) (found map[K]V, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("cms: source fetch panicked: %v", p)
			slog.ErrorContext(ctx, "cms.source_panic", "panic", p, "stack", string(debug.Stack()))
		}
	}()

	return st.src.fetch(ctx, keys)
}

func (st *sourceState[K, V]) read(keys []K) (map[K]V, error) {
	out := make(map[K]V, len(keys))
	var errs []error
	for _, k := range keys {
		r := st.done[k]
		if r.err != nil {
			errs = append(errs, r.err)
		} else if r.found {
			out[k] = r.v
		}
	}
	if len(errs) > 0 {
		return out, errs[0]
	}

	return out, nil
}

// parallel runs fn(i) for i < n, each on its own task with its own
// ResolveContext, and waits for them all. A panic is logged and leaves that
// item's result as fn left it.
func (rc *ResolveContext) parallel(n int, fn func(rc *ResolveContext, i int)) {
	if n == 0 {
		return
	}
	if n == 1 {
		func() {
			defer recoverResolve(rc)
			fn(rc, 0)
		}()

		return
	}
	b := rc.batch
	b.mu.Lock()
	b.running += n
	b.mu.Unlock()
	rc.task.state.Store(taskLoading)
	var wg sync.WaitGroup
	for i := range n {
		child := *rc
		child.task = &task{}
		wg.Go(func() {
			defer b.release()
			defer child.task.state.Store(taskDone)
			defer recoverResolve(rc)
			fn(&child, i)
		})
	}
	b.release()
	wg.Wait()
	b.acquire()
	rc.task.state.Store(taskRunning)
}

// once runs compute for key once per request; a concurrent caller parks
// until it is done (so the computing task's loads can go out).
type onceMap[V any] struct {
	mu   sync.Mutex
	done map[string]*onceEntry[V]
}

type onceEntry[V any] struct {
	ready chan struct{}
	v     V
}

func (m *onceMap[V]) get(rc *ResolveContext, key string, compute func() V) V {
	m.mu.Lock()
	if m.done == nil {
		m.done = map[string]*onceEntry[V]{}
	}
	if e, ok := m.done[key]; ok {
		m.mu.Unlock()
		select {
		case <-e.ready:
		default:
			rc.batch.release()
			<-e.ready
			rc.batch.acquire()
		}

		return e.v
	}
	e := &onceEntry[V]{ready: make(chan struct{})}
	m.done[key] = e
	m.mu.Unlock()
	defer close(e.ready)
	e.v = compute()

	return e.v
}

// recoverResolve logs a panic of one block or field, which leaves it out.
func recoverResolve(ctx context.Context) {
	if p := recover(); p != nil {
		slog.ErrorContext(ctx, "cms.resolve_panic", "panic", p, "stack", string(debug.Stack()))
	}
}
