package portfolio

import (
	"math/big"
	"regexp"
)

type PositionValue struct {
	InvestedCost *Decimal
	CurrentValue *Decimal
}

type ValueTotal struct {
	Amount  *Decimal
	Partial bool
}

type Valuation struct {
	Positions    map[string]PositionValue
	InvestedCost ValueTotal
	CurrentValue ValueTotal
}

var unsignedDecimal = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)

// CalculateValuation sums exact amounts before rounding totals to paise.
func CalculateValuation(snapshot Snapshot) Valuation {
	prices := valuationPrices(snapshot)
	result := Valuation{Positions: make(map[string]PositionValue, len(snapshot.Holdings))}
	var invested, current big.Rat
	investedCount, currentCount := 0, 0
	for _, holding := range snapshot.Holdings {
		var position PositionValue
		if cost := positionAmount(holding.Quantity, holding.AverageCost); cost != nil {
			invested.Add(&invested, cost)
			investedCount++
			position.InvestedCost = rupees(cost)
		}
		if value := positionAmount(holding.Quantity, prices[holding.Instrument.ID]); value != nil {
			current.Add(&current, value)
			currentCount++
			position.CurrentValue = rupees(value)
		}
		result.Positions[holding.Instrument.ID] = position
	}
	result.InvestedCost = valuationTotal(&invested, investedCount, snapshot)
	result.CurrentValue = valuationTotal(&current, currentCount, snapshot)
	return result
}

func valuationPrices(snapshot Snapshot) map[string]*Decimal {
	prices := make(map[string]*Decimal, len(snapshot.Holdings))
	for _, quote := range snapshot.Quotes {
		prices[quote.InstrumentID] = quote.Price
	}
	for _, holding := range snapshot.Holdings {
		if prices[holding.Instrument.ID] == nil {
			prices[holding.Instrument.ID] = holding.HoldingsLTP
		}
	}
	return prices
}

func positionAmount(quantity Decimal, unitPrice *Decimal) *big.Rat {
	if unitPrice == nil || !unsignedDecimal.MatchString(string(quantity)) || !unsignedDecimal.MatchString(string(*unitPrice)) {
		return nil
	}
	count, _ := new(big.Rat).SetString(string(quantity))
	price, _ := new(big.Rat).SetString(string(*unitPrice))
	return count.Mul(count, price)
}

func valuationTotal(total *big.Rat, known int, snapshot Snapshot) ValueTotal {
	complete := snapshot.HoldingsComplete && known == len(snapshot.Holdings)
	if known == 0 && !complete {
		return ValueTotal{}
	}
	return ValueTotal{Amount: rupees(total), Partial: !complete}
}

func rupees(amount *big.Rat) *Decimal {
	value := Decimal(amount.FloatString(2))
	return &value
}
