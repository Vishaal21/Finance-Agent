package portfolio

import (
	"math/big"
	"time"
)

// StockPriceMove compares a checked quote with its own previous reference close.
type StockPriceMove struct {
	Price      Decimal
	Close      Decimal
	Amount     Decimal
	Percentage Decimal
	Direction  int
	difference *big.Rat
}

// MeasureStockPriceMove requires a trade from the same local calendar day as now.
func MeasureStockPriceMove(quote Quote, now time.Time) *StockPriceMove {
	if quote.ObservedAt == nil || quote.ObservedAt.After(now) ||
		quote.ObservedAt.In(now.Location()).Format(time.DateOnly) != now.Format(time.DateOnly) {
		return nil
	}
	price := positionAmount("1", quote.Price)
	close := positionAmount("1", quote.PreviousClose)
	if price == nil || close == nil || price.Sign() <= 0 || close.Sign() <= 0 {
		return nil
	}
	difference := new(big.Rat).Sub(price, close)
	direction := difference.Sign()
	difference.Abs(difference)
	percentage := new(big.Rat).Quo(difference, close)
	percentage.Mul(percentage, big.NewRat(100, 1))
	return &StockPriceMove{
		Price: *rupees(price), Close: *rupees(close),
		Amount: *rupees(difference), Percentage: Decimal(percentage.FloatString(2)), Direction: direction,
		difference: difference,
	}
}

// CurrentSharesDifference values the difference at the given share count.
func (move StockPriceMove) CurrentSharesDifference(quantity Decimal) *Decimal {
	unit := Decimal("1")
	shares := positionAmount(quantity, &unit)
	if shares == nil || shares.Sign() <= 0 {
		return nil
	}
	return rupees(shares.Mul(shares, move.difference))
}
