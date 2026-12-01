package portfolio

import (
	"math/big"
	"sort"
	"strings"
	"time"
)

const UnknownSector = "Unknown sector"

func SectorName(label string) string {
	label = strings.TrimSpace(label)
	switch strings.ToLower(label) {
	case "", "unknown", "unknown sector", "unclassified":
		return UnknownSector
	case "fmcg", "fast-moving consumer goods", "fast moving consumer goods":
		return "FMCG"
	default:
		return label
	}
}

// CalculateSectorValue totals one known sector. Unclassified positions can make
// the result incomplete even when every classified position has a usable value.
func CalculateSectorValue(snapshot Snapshot, sector string, invested bool) ValueTotal {
	prices := valuationPrices(snapshot)
	var total big.Rat
	partial := !snapshot.HoldingsComplete
	known := false
	for _, holding := range snapshot.Holdings {
		label := SectorName(holding.Sector)
		if label == UnknownSector {
			partial = true
			continue
		}
		if !strings.EqualFold(label, sector) {
			continue
		}
		price := prices[holding.Instrument.ID]
		if invested {
			price = holding.AverageCost
		}
		if value := positionAmount(holding.Quantity, price); value != nil {
			total.Add(&total, value)
			known = true
		} else {
			partial = true
		}
	}
	if !known && partial {
		return ValueTotal{}
	}
	return ValueTotal{Amount: rupees(&total), Partial: partial}
}

type ExposureGroup struct {
	Label   string
	Stocks  []string
	Value   *Decimal
	Weight  *Decimal
	Partial bool
}

type Exposure struct {
	Allocation     []ExposureGroup
	Largest        []string
	Total          ValueTotal
	PricedHoldings int
	HoldingCount   int
	OldestTrade    *time.Time
	UndatedPrices  int
}

// CalculateExposure uses the same price selection as Holdings and groups by stock or sector.
func CalculateExposure(snapshot Snapshot, bySector bool) Exposure {
	type group struct {
		ExposureGroup
		value  big.Rat
		priced int
	}
	result := Exposure{HoldingCount: len(snapshot.Holdings)}
	prices := valuationPrices(snapshot)
	tradeTimes := make(map[string]*time.Time, len(snapshot.Quotes))
	for _, quote := range snapshot.Quotes {
		if quote.Price != nil {
			tradeTimes[quote.InstrumentID] = quote.ObservedAt
		}
	}
	var total big.Rat
	groups := make(map[string]*group)
	for _, holding := range snapshot.Holdings {
		id, stock := holding.Instrument.ID, holding.Instrument.Symbol
		if holding.Instrument.Exchange != "" {
			stock += " (" + holding.Instrument.Exchange + ")"
		}
		key, label := id, stock
		if bySector {
			label = SectorName(holding.Sector)
			key = strings.ToLower(label)
		}
		bucket := groups[key]
		if bucket == nil {
			bucket = &group{ExposureGroup: ExposureGroup{Label: label}}
			groups[key] = bucket
		}
		bucket.Stocks = append(bucket.Stocks, stock)
		value := positionAmount(holding.Quantity, prices[id])
		if value == nil {
			continue
		}
		bucket.value.Add(&bucket.value, value)
		bucket.priced++
		total.Add(&total, value)
		result.PricedHoldings++
		tradeTime := tradeTimes[id]
		if tradeTime == nil || tradeTime.IsZero() {
			result.UndatedPrices++
		} else if result.OldestTrade == nil || tradeTime.Before(*result.OldestTrade) {
			result.OldestTrade = tradeTime
		}
	}
	result.Total = valuationTotal(&total, result.PricedHoldings, snapshot)
	ordered := make([]*group, 0, len(groups))
	for _, bucket := range groups {
		ordered = append(ordered, bucket)
	}
	sort.Slice(ordered, func(i, j int) bool {
		left, right := ordered[i], ordered[j]
		if (left.priced > 0) != (right.priced > 0) {
			return left.priced > 0
		}
		if order := left.value.Cmp(&right.value); order != 0 {
			return order > 0
		}
		return left.Label < right.Label
	})
	for _, bucket := range ordered {
		sort.Strings(bucket.Stocks)
		bucket.Partial = bucket.priced < len(bucket.Stocks)
		if bucket.priced > 0 {
			bucket.Value = rupees(&bucket.value)
			if total.Sign() > 0 {
				weight := new(big.Rat).Quo(&bucket.value, &total)
				weight.Mul(weight, big.NewRat(100, 1))
				percent := Decimal(weight.FloatString(2))
				bucket.Weight = &percent
				if bucket.value.Cmp(&ordered[0].value) == 0 {
					result.Largest = append(result.Largest, bucket.Label)
				}
			}
		}
		result.Allocation = append(result.Allocation, bucket.ExposureGroup)
	}
	return result
}
