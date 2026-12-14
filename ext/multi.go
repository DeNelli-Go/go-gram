package ext

import (
	"context"
	"errors"
	"sync"

	gogram "denelli.in/gogram/gogram"
)

// Bot is one bot client with the dispatcher that serves it.
type Bot struct {
	Name       string
	Client     *gogram.Client
	Dispatcher *Dispatcher
}

// Multi runs several bots in one process, each with its own dispatcher and
// its own session.
type Multi struct {
	mu   sync.Mutex
	bots []Bot
}

// NewMulti returns an empty group of bots.
func NewMulti() *Multi { return &Multi{} }

// Add registers a bot. The name only shows up in errors.
func (m *Multi) Add(name string, c *gogram.Client, d *Dispatcher) *Multi {
	m.mu.Lock()
	m.bots = append(m.bots, Bot{Name: name, Client: c, Dispatcher: d})
	m.mu.Unlock()
	return m
}

// Bots returns the registered bots.
func (m *Multi) Bots() []Bot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Bot(nil), m.bots...)
}

// Run hooks every dispatcher and runs every client until the context ends.
// If one bot fails the others keep going; the first error is returned once
// they have all stopped.
func (m *Multi) Run(ctx context.Context) error {
	bots := m.Bots()
	if len(bots) == 0 {
		return errors.New("ext: no bots to run")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		firstErr error
	)
	for _, b := range bots {
		wg.Add(1)
		go func(b Bot) {
			defer wg.Done()
			NewUpdater(b.Client, b.Dispatcher).Hook(ctx)
			if err := b.Client.Run(ctx); err != nil && ctx.Err() == nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
			}
		}(b)
	}
	wg.Wait()
	return firstErr
}
