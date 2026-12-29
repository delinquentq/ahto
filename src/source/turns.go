package source

import (
	"context"
	"runtime"
	"sync"
	"time"

	"golang.org/x/sync/semaphore"

	"github.com/inorbithr/ahto/src/buildhealth"
)

// turnMemory is the engine memory one turn stands for: three explain_symbol at once fit an engine
// with 1 GB on a large repository, four sometimes do not (atlas/studies/0156).
const turnMemory = 300 << 20

// A slow question must not stop the others: it keeps its turn for turnHold and then computes on
// without one. So a turn comes free every turnHold at the latest; behind a long line nobody waits
// longer than turnWait.
const (
	turnHold = 2 * time.Second
	turnWait = 10 * time.Second
)

// turns lets as many built-ins compute at the same time as the engine's memory holds; the others
// wait for a turn. DuckDB bounds the memory of the engine only, not of a query, so without it a
// few agents that ask at once take each other's memory and all of them fail.
type turns struct {
	sem *semaphore.Weighted
	n   int64
}

// newTurns is the turns of an engine with memory bytes; 0 is an engine without a limit.
func newTurns(memory int64) *turns {
	n := int64(runtime.GOMAXPROCS(0))
	if memory > 0 {
		n = max(min(n, memory/turnMemory), 1)
	}
	return turnsOf(n)
}

func turnsOf(n int64) *turns { return &turns{semaphore.NewWeighted(n), n} }

// run runs do in a turn. When the engine has no memory left for it, do runs once more with every
// turn, so no other built-in runs beside it. Waiting ends with ctx.
func (t *turns) run(ctx context.Context, do func() error) error {
	err := t.with(ctx, 1, do)
	if t.n > 1 && lacksMemory(err) {
		err = t.with(ctx, t.n, do)
	}
	return err
}

// lacksMemory is whether err says that the engine had no memory left.
func lacksMemory(err error) bool {
	return err != nil && ownLack(err) && buildhealth.IsOutOfMemory(err)
}

func (t *turns) with(ctx context.Context, n int64, do func() error) error {
	wait, cancel := context.WithTimeout(ctx, turnWait)
	err := t.sem.Acquire(wait, n)
	cancel()
	if err != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
		return do()
	}
	release := sync.OnceFunc(func() { t.sem.Release(n) })
	defer release()
	defer time.AfterFunc(turnHold, release).Stop()
	return do()
}
