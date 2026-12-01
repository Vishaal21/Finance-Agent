// Package portfolio defines broker independent equity data.
package portfolio

import "time"

// Decimal is an exact base ten string.
type Decimal string

type Instrument struct {
	ID       string // Stable identity, such as ISIN; not a broker login token.
	Symbol   string
	Exchange string
}

type Holding struct {
	Instrument         Instrument
	Quantity           Decimal
	Sector             string   `json:",omitempty"` // Blank when a classification is unavailable.
	AverageCost        *Decimal // Nil means unknown, not zero. INR per share.
	HoldingsLTP        *Decimal // Price returned with the holding, independent of the market quote.
	ReportedPnL        *Decimal // Broker-reported unrealized INR for the entire holding.
	ReportedPnLPercent *Decimal // Percentage points relative to the holding's cost.
}

type Quote struct {
	InstrumentID  string
	Price         *Decimal   // INR per share; nil means unavailable.
	ObservedAt    *time.Time // Nil means the source did not provide a time.
	PreviousClose *Decimal   `json:",omitempty"` // The broker's reference close, INR per share.
}

type Snapshot struct {
	Origin                  string // "demo" or "live"
	Provider                string
	CapturedAt              time.Time
	HoldingsComplete        bool // True only when completeness is verified.
	ReportedTotalPnL        *Decimal
	ReportedTotalPnLPercent *Decimal
	Holdings                []Holding
	Quotes                  []Quote    // Missing entries remain missing; never fill with zero.
	Valuation               *Valuation `json:",omitempty"`
}
