package source

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/inorbithr/ahto/src/query"
)

func TestTurnsOfMemory(t *testing.T) {
	procs := int64(runtime.GOMAXPROCS(0))
	for memory, want := range map[int64]int64{0: procs, 1: 1, turnMemory: 1, 3 * turnMemory: min(3, procs), 1 << 50: procs} {
		if got := newTurns(memory).n; got != want {
			t.Errorf("%d bytes: %d turns, want %d", memory, got, want)
		}
	}
}

// Four turns, sixteen questions: never more than four compute at once. One that runs out of
// memory beside others is asked again alone and answers; one that runs out alone says so.
func TestTurnsAskAgainAlone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := turnsOf(4)
		lack := &query.QueryError{Kind: "out of memory", Message: "failed to allocate data of size 1.0 MiB"}
		var running, most atomic.Int64
		ask := func(fails func(beside int64) bool) (tries int, err error) {
			err = q.run(t.Context(), func() error {
				tries++
				n := running.Add(1)
				defer running.Add(-1)
				for m := most.Load(); n > m && !most.CompareAndSwap(m, n); m = most.Load() {
				}
				time.Sleep(time.Second)
				if fails(running.Load() - 1) {
					return lack
				}
				return nil
			})
			return tries, err
		}
		var wg sync.WaitGroup
		for i := range 16 {
			wg.Go(func() {
				tries, err := ask(func(beside int64) bool { return i%4 == 0 && beside > 0 })
				if err != nil || tries > 2 {
					t.Errorf("question %d: %d tries, %v", i, tries, err)
				}
			})
		}
		wg.Wait()
		if most.Load() != 4 {
			t.Errorf("%d at once, want 4", most.Load())
		}
		if tries, err := ask(func(int64) bool { return true }); tries != 2 || !errors.Is(err, lack) {
			t.Errorf("too large alone: %d tries, %v", tries, err)
		}
		if tries, err := ask(func(int64) bool { return false }); tries != 1 || err != nil {
			t.Errorf("after it: %d tries, %v", tries, err)
		}
	})
}

// Waiting for a turn ends with the call, and a question that fails for another reason is asked once.
func TestTurnsWaitEndsWithTheCall(t *testing.T) {
	q := turnsOf(1)
	if err := q.run(t.Context(), func() error {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		return q.run(ctx, func() error { t.Error("ran without a turn"); return nil })
	}); !errors.Is(err, context.Canceled) {
		t.Errorf("a call that ended: %v", err)
	}
	other, tries := errors.New("other"), 0
	if err := turnsOf(4).run(t.Context(), func() error { tries++; return other }); !errors.Is(err, other) || tries != 1 {
		t.Errorf("%d tries, %v", tries, err)
	}
}
