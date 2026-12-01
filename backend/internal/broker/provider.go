// Package broker defines the data boundary used by portfolio services.
package broker

import (
	"context"
	"errors"

	"portfoliolens/backend/internal/portfolio"
)

// Provider is implemented by each broker adapter and the future example source.
// Implementations are bound to one authenticated account on the server.
// Credentials and provider response formats must not enter portfolio services.
// This contract covers equity holdings only.
type Provider interface {
	FetchSnapshot(ctx context.Context) (portfolio.Snapshot, error)
}

// Session is an authenticated provider whose connection can be closed.
type Session interface {
	Provider
	Logout(ctx context.Context) error
}

// EquityPrices is the optional market-data capability of an authenticated session.
type EquityPrices interface {
	FetchEquityQuote(ctx context.Context, exchange, symbol string) (EquityQuote, error)
}

type EquityQuote struct {
	Exchange string
	Symbol   string
	Quote    portfolio.Quote
}

var (
	ErrSetup           = errors.New("broker setup is missing or invalid")
	ErrLogin           = errors.New("broker rejected the login")
	ErrExpired         = errors.New("broker session expired or is invalid")
	ErrBroker          = errors.New("broker request failed")
	ErrInvalidHoldings = errors.New("broker returned invalid holdings")
	ErrInstrument      = errors.New("stock symbol could not be uniquely resolved on the exchange")
)
