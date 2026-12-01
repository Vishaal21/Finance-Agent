package portfolio

import (
	"slices"
	"testing"
)

func TestSectorExposureUsesPricedEquityAndKeepsUnknownHoldings(t *testing.T) {
	price := Decimal("10")
	snapshot := Snapshot{HoldingsComplete: true, Holdings: []Holding{
		{Instrument: Instrument{ID: "a", Symbol: "A"}, Sector: "Banking", Quantity: "5", HoldingsLTP: &price},
		{Instrument: Instrument{ID: "b", Symbol: "B"}, Sector: "banking", Quantity: "3", HoldingsLTP: &price},
		{Instrument: Instrument{ID: "c", Symbol: "C"}, Sector: "Technology", Quantity: "8", HoldingsLTP: &price},
		{Instrument: Instrument{ID: "d", Symbol: "D"}, Quantity: "4", HoldingsLTP: &price},
		{Instrument: Instrument{ID: "e", Symbol: "E"}, Sector: "Energy", Quantity: "7"},
	}}
	result := CalculateExposure(snapshot, true)
	if result.Total.Amount == nil || *result.Total.Amount != "200.00" || !result.Total.Partial || result.PricedHoldings != 4 || result.UndatedPrices != 4 {
		t.Fatalf("unexpected coverage: %+v", result)
	}
	if !slices.Equal(result.Largest, []string{"Banking", "Technology"}) {
		t.Fatalf("largest groups = %v", result.Largest)
	}
	banking, unknown, energy := result.Allocation[0], result.Allocation[2], result.Allocation[3]
	if banking.Value == nil || *banking.Value != "80.00" || banking.Weight == nil || *banking.Weight != "40.00" || !slices.Equal(banking.Stocks, []string{"A", "B"}) {
		t.Fatalf("unexpected Banking group: %+v", banking)
	}
	if unknown.Label != UnknownSector || unknown.Weight == nil || *unknown.Weight != "20.00" || energy.Value != nil || energy.Weight != nil {
		t.Fatalf("unexpected unknown or unavailable group: %+v %+v", unknown, energy)
	}
}

func TestStockExposureRanksBeforeRoundingAndOmitsZeroWeights(t *testing.T) {
	price, higher, zero := Decimal("0.001"), Decimal("0.002"), Decimal("0")
	snapshot := Snapshot{HoldingsComplete: true, Holdings: []Holding{
		{Instrument: Instrument{ID: "a", Symbol: "A"}, Quantity: "1", HoldingsLTP: &price},
		{Instrument: Instrument{ID: "b", Symbol: "B"}, Quantity: "1", HoldingsLTP: &higher},
	}}
	result := CalculateExposure(snapshot, false)
	if !slices.Equal(result.Largest, []string{"B"}) || result.Total.Amount == nil || *result.Total.Amount != "0.00" || result.Allocation[0].Weight == nil || *result.Allocation[0].Weight != "66.67" {
		t.Fatalf("unexpected ranking: %+v", result)
	}
	snapshot.Quotes = []Quote{{InstrumentID: "a", Price: &zero}, {InstrumentID: "b", Price: &zero}}
	result = CalculateExposure(snapshot, false)
	if len(result.Largest) != 0 || result.Allocation[0].Weight != nil || result.Allocation[1].Weight != nil {
		t.Fatalf("unexpected zero-value result: %+v", result)
	}
}
