package cms

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fetchLog struct {
	mu    sync.Mutex
	calls [][]int64
}

func (l *fetchLog) source(found func(id int64) bool) *Source[int64, string] {
	return NewSource(func(_ context.Context, ids []int64) (map[int64]string, error) {
		l.mu.Lock()
		l.calls = append(l.calls, slices.Sorted(slices.Values(ids)))
		l.mu.Unlock()
		out := map[int64]string{}
		for _, id := range ids {
			if found(id) {
				out[id] = "p" + formatNumber(float64(id))
			}
		}

		return out, nil
	})
}

func testRC(ctx context.Context) *ResolveContext {
	return (*CMS)(nil).newResolveContext(ctx, Locales{Locale: "en"}, time.Now())
}

func TestLoadsOfConcurrentTasksGoOutAsOneWave(t *testing.T) {
	var products, categories fetchLog
	productSrc := products.source(func(id int64) bool { return id != 99 })
	categorySrc := categories.source(func(int64) bool { return true })
	rc := testRC(context.Background())
	ids := []int64{1, 2, 3, 1, 2, 99, 3, 1, 2, 3, 99, 4}
	got := make([]string, len(ids))
	rc.parallel(len(ids), func(rc *ResolveContext, i int) {
		p, ok, err := rc.Load(productSrc, ids[i])
		if err != nil || !ok {
			return
		}
		// the product's category goes in the next wave.
		c, _, _ := rc.Load(categorySrc, ids[i]*10)
		got[i] = p + "/" + c
	})
	if len(products.calls) != 1 || !slices.Equal(products.calls[0], []int64{1, 2, 3, 4, 99}) {
		t.Fatalf("product fetches = %v, want one of each id", products.calls)
	}
	if len(categories.calls) != 1 || len(categories.calls[0]) != 4 {
		t.Fatalf("category fetches = %v", categories.calls)
	}
	if got[0] != "p1/p10" || got[5] != "" || got[11] != "p4/p40" {
		t.Fatalf("results = %v", got)
	}
	// cached for the request, the missing record too.
	if _, ok, _ := rc.Load(productSrc, 99); ok || len(products.calls) != 1 {
		t.Fatalf("a cached miss was fetched again: %v", products.calls)
	}
}

func TestNestedTasksShareTheWave(t *testing.T) {
	var products fetchLog
	src := products.source(func(int64) bool { return true })
	rc := testRC(context.Background())
	var n atomic.Int32
	rc.parallel(3, func(rc *ResolveContext, block int) {
		rc.parallel(10, func(rc *ResolveContext, row int) {
			if _, ok, _ := rc.Load(src, int64(row%4)); ok {
				n.Add(1)
			}
		})
	})
	if len(products.calls) != 1 || n.Load() != 30 {
		t.Fatalf("fetches = %v, loads = %d", products.calls, n.Load())
	}
}

func TestAPanickingTaskDoesNotStopTheOthers(t *testing.T) {
	var products fetchLog
	src := products.source(func(int64) bool { return true })
	rc := testRC(context.Background())
	got := make([]bool, 3)
	rc.parallel(3, func(rc *ResolveContext, i int) {
		if i == 1 {
			panic("boom")
		}
		_, got[i], _ = rc.Load(src, int64(i))
	})
	if !got[0] || !got[2] {
		t.Fatalf("results = %v", got)
	}
}

func TestALoadOffTheResolvingGoroutineIsRefused(t *testing.T) {
	var products fetchLog
	src := products.source(func(int64) bool { return true })
	rc := testRC(context.Background())
	var errs [2]error
	rc.parallel(2, func(rc *ResolveContext, i int) {
		done := make(chan struct{})
		var inner error
		go func() {
			defer close(done)
			// the task is parked in its own Load or still running: refused or served, never hung.
			_, _, inner = rc.Load(src, 7)
		}()
		_, _, own := rc.Load(src, int64(i))
		<-done
		// A task is not told apart from a goroutine it started: whichever
		// loads first is served and the other, while it waits, is refused.
		switch {
		case own != nil && !errors.Is(own, ErrLoadOutsideResolve):
			errs[i] = own
		case inner != nil && !errors.Is(inner, ErrLoadOutsideResolve):
			errs[i] = inner
		case own != nil && inner != nil:
			errs[i] = errors.New("both loads refused")
		}
	})
	if errs[0] != nil || errs[1] != nil {
		t.Fatal(errs)
	}
	// after Resolve returned.
	var leaked *ResolveContext
	rc.parallel(2, func(rc *ResolveContext, i int) {
		if i == 0 {
			leaked = rc
		}
	})
	if _, _, err := leaked.Load(src, 1); !errors.Is(err, ErrLoadOutsideResolve) {
		t.Fatalf("a load after the task ended: %v", err)
	}
}

func TestACancelledContextWakesTheWaiters(t *testing.T) {
	block := make(chan struct{})
	src := NewSource(func(ctx context.Context, ids []int64) (map[int64]string, error) {
		select {
		case <-block:
		case <-ctx.Done():
		}

		return nil, ctx.Err()
	})
	ctx, cancel := context.WithCancel(context.Background())
	rc := testRC(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		rc.parallel(2, func(rc *ResolveContext, i int) {
			if i == 0 {
				_, _, _ = rc.Load(src, 1)

				return
			}
			// parks forever on a channel nobody closes until the cancel.
			select {
			case <-rc.Done():
			case <-time.After(5 * time.Second):
			}
		})
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the request hung after its context was cancelled")
	}
	close(block)
}
