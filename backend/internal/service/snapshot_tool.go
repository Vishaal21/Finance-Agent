package service

import (
	"context"
	"errors"

	"portfoliolens/backend/internal/broker"
	"portfoliolens/backend/internal/portfolio"
)

// GetSnapshot fetches holdings and quotes through the owner's active broker session.
// If the fetch fails, the connection view carries the error and any stale snapshot.
func (c *Connection) GetSnapshot(ctx context.Context, owner string) ConnectionView {
	c.mu.Lock()
	defer c.mu.Unlock()
	if owner == "" || owner != c.owner {
		return ConnectionView{Err: broker.ErrExpired}
	}
	if c.session == nil {
		c.view.Err = broker.ErrExpired
		return c.view
	}
	return c.fetchSnapshot(ctx)
}

// fetchSnapshot updates the connection while the caller holds its lock.
func (c *Connection) fetchSnapshot(ctx context.Context) ConnectionView {
	snapshot, err := c.session.FetchSnapshot(ctx)
	if errors.Is(err, broker.ErrExpired) {
		c.session = nil
	}
	c.view.Connected = c.session != nil
	c.view.Err = err
	if err == nil {
		valuation := portfolio.CalculateValuation(snapshot)
		snapshot.Valuation = &valuation
		c.view.Snapshot = &snapshot
	}
	c.view.Stale = err != nil && c.view.Snapshot != nil
	return c.view
}
