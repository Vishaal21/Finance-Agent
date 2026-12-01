package service

import (
	"context"
	"errors"
	"sync"

	"portfoliolens/backend/internal/broker"
	"portfoliolens/backend/internal/portfolio"
)

// Connection holds one local account in memory. Only the browser that
// connected it can read, refresh or disconnect it.
type Connection struct {
	mu      sync.Mutex
	owner   string
	session broker.Session
	view    ConnectionView
}

type ConnectionView struct {
	Connected bool
	Snapshot  *portfolio.Snapshot
	Stale     bool
	Err       error
}

// View returns the last capture for the owner. Treat the snapshot as read-only.
func (c *Connection) View(owner string) ConnectionView {
	c.mu.Lock()
	defer c.mu.Unlock()
	if owner == "" || owner != c.owner {
		return ConnectionView{}
	}
	return c.view
}

func (c *Connection) equityQuote(ctx context.Context, owner, exchange, symbol string) (broker.EquityQuote, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if owner == "" || owner != c.owner || c.session == nil {
		return broker.EquityQuote{}, broker.ErrExpired
	}
	prices, ok := c.session.(broker.EquityPrices)
	if !ok {
		return broker.EquityQuote{}, broker.ErrBroker
	}
	quote, err := prices.FetchEquityQuote(ctx, exchange, symbol)
	if errors.Is(err, broker.ErrExpired) {
		c.session = nil
		c.view.Connected = false
		c.view.Stale = c.view.Snapshot != nil
		c.view.Err = err
	}
	return quote, err
}

func (c *Connection) Restore(ctx context.Context, owner string, resume func(context.Context) (broker.Session, error)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.owner != "" && (c.session != nil || !errors.Is(c.view.Err, ErrSavedSetupUnreadable)) {
		return
	}
	session, err := resume(ctx)
	c.owner, c.session, c.view.Err = owner, session, err
	if session != nil {
		c.fetchSnapshot(ctx)
	}
}

func (c *Connection) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.owner, c.session, c.view = "", nil, ConnectionView{}
}

func (c *Connection) Connect(ctx context.Context, owner string, login func(context.Context) (broker.Session, error)) ConnectionView {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ctx.Err() != nil {
		return ConnectionView{Err: broker.ErrBroker}
	}

	// Clear previous holdings even if login for a different account fails.
	previous := c.session
	c.owner, c.session, c.view = owner, nil, ConnectionView{}
	if previous != nil {
		_ = previous.Logout(ctx)
	}
	session, err := login(ctx)
	if err != nil {
		c.view.Err = err
		return c.view
	}
	c.session = session
	return c.fetchSnapshot(ctx)
}

func (c *Connection) Disconnect(ctx context.Context, owner string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if owner == "" || owner != c.owner {
		return nil
	}
	session := c.session
	c.owner, c.session, c.view = "", nil, ConnectionView{}
	if session == nil {
		return nil
	}
	err := session.Logout(ctx)
	if errors.Is(err, broker.ErrExpired) {
		return nil
	}
	return err
}
