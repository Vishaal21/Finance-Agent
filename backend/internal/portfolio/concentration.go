package portfolio

import "math/big"

type StockConcentration struct {
	Symbols []string
	Value   Decimal
	Percent Decimal
}

// LargestStockConcentration measures each largest holding against complete, priced equity.
func LargestStockConcentration(snapshot Snapshot) *StockConcentration {
	if !snapshot.HoldingsComplete {
		return nil
	}
	prices := valuationPrices(snapshot)
	var total, largest big.Rat
	var symbols []string
	for _, holding := range snapshot.Holdings {
		value := positionAmount(holding.Quantity, prices[holding.Instrument.ID])
		if value == nil {
			return nil
		}
		total.Add(&total, value)
		switch value.Cmp(&largest) {
		case 1:
			largest.Set(value)
			symbols = append(symbols[:0], holding.Instrument.Symbol)
		case 0:
			symbols = append(symbols, holding.Instrument.Symbol)
		}
	}
	if total.Sign() == 0 {
		return nil
	}
	percentage := new(big.Rat).Quo(&largest, &total)
	percentage.Mul(percentage, big.NewRat(100, 1))
	return &StockConcentration{Symbols: symbols, Value: *rupees(&largest), Percent: Decimal(percentage.FloatString(1))}
}
