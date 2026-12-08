package ext

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"sync"
)

// ErrorHandler decides what happens when a handler returns an error or
// panics. Returning ErrEndGroups stops the remaining groups.
type ErrorHandler func(ctx context.Context, c *Context, h Handler, err error) error

// Dispatcher routes updates to handlers. Handlers live in numbered groups.
// Groups run in ascending order, and inside a group the first handler that
// takes the update runs and the rest of that group is skipped.
type Dispatcher struct {
	mu         sync.RWMutex
	groups     map[int][]Handler
	order      []int
	middleware []Middleware
	onError    ErrorHandler
	sem        chan struct{}
	wg         sync.WaitGroup
}

// NewDispatcher returns an empty dispatcher.
func NewDispatcher() *Dispatcher {
	return &Dispatcher{groups: map[int][]Handler{}, onError: defaultErrorHandler}
}

func defaultErrorHandler(_ context.Context, _ *Context, h Handler, err error) error {
	fmt.Fprintf(os.Stderr, "ext: handler %s: %v\n", h.Name(), err)
	return nil
}

// Add puts a handler in group 0.
func (d *Dispatcher) Add(h Handler) { d.AddToGroup(0, h) }

// AddToGroup puts a handler in the given group.
func (d *Dispatcher) AddToGroup(group int, h Handler) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, ok := d.groups[group]; !ok {
		d.order = append(d.order, group)
		sort.Ints(d.order)
	}
	d.groups[group] = append(d.groups[group], h)
}

// Use adds middleware. The first one added is the outermost.
func (d *Dispatcher) Use(m ...Middleware) {
	d.mu.Lock()
	d.middleware = append(d.middleware, m...)
	d.mu.Unlock()
}

// OnError replaces the default error handler, which prints to stderr.
func (d *Dispatcher) OnError(h ErrorHandler) {
	d.mu.Lock()
	if h == nil {
		h = defaultErrorHandler
	}
	d.onError = h
	d.mu.Unlock()
}

// MaxConcurrent limits how many updates run at once in Dispatch. Zero
// means no limit.
func (d *Dispatcher) MaxConcurrent(n int) {
	d.mu.Lock()
	if n > 0 {
		d.sem = make(chan struct{}, n)
	} else {
		d.sem = nil
	}
	d.mu.Unlock()
}

// Wait blocks until every update started by Dispatch has finished.
func (d *Dispatcher) Wait() { d.wg.Wait() }

// Dispatch handles an update in its own goroutine, honoring MaxConcurrent.
func (d *Dispatcher) Dispatch(ctx context.Context, c *Context) {
	d.mu.RLock()
	sem := d.sem
	d.mu.RUnlock()
	d.wg.Add(1)
	go func() {
		defer d.wg.Done()
		if sem != nil {
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
		}
		if ctx.Err() != nil {
			return // a slot opened up after shutdown began
		}
		d.Process(ctx, c)
	}()
}

// Process handles an update on the calling goroutine and returns once every
// group has run. It reports whether any handler took the update.
func (d *Dispatcher) Process(ctx context.Context, c *Context) bool {
	d.mu.RLock()
	order := append([]int(nil), d.order...)
	groups := make(map[int][]Handler, len(d.groups))
	for k, v := range d.groups {
		groups[k] = v
	}
	mws := append([]Middleware(nil), d.middleware...)
	onError := d.onError
	d.mu.RUnlock()

	handled := false
	for _, g := range order {
		for _, h := range groups[g] {
			if !h.Check(c) {
				continue
			}
			handled = true
			err := d.run(ctx, c, h, mws)
			if err != nil && !errors.Is(err, ErrContinueGroups) {
				if errors.Is(err, ErrEndGroups) {
					return true
				}
				err = onError(ctx, c, h, err)
				if errors.Is(err, ErrEndGroups) {
					return true
				}
			}
			break // one handler per group
		}
	}
	return handled
}

type panicError struct{ v any }

func (p panicError) Error() string { return fmt.Sprintf("panic: %v", p.v) }

func (d *Dispatcher) run(ctx context.Context, c *Context, h Handler, mws []Middleware) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = panicError{r}
		}
	}()
	fn := HandlerFunc(h.Handle)
	for i := len(mws) - 1; i >= 0; i-- {
		fn = mws[i](fn)
	}
	return fn(ctx, c)
}
