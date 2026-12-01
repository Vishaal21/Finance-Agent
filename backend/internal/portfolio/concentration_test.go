package portfolio

import (
	"slices"
	"testing"
)

func TestLargestStockConcentration(t *testing.T) {
	demo := ExampleSnapshot()
	largest := LargestStockConcentration(demo)
	if largest == nil || !slices.Equal(largest.Symbols, []string{"ARBOR"}) || largest.Value != "13413.60" || largest.Percent != "76.6" {
		t.Fatalf("unexpected demo concentration: %+v", largest)
	}

	firstPrice, secondPrice, zero := Decimal("10.003"), Decimal("10.002"), Decimal("0")
	fallback := Decimal("0.01")
	holdings := []Holding{
		{Instrument: Instrument{ID: "A", Symbol: "A"}, Quantity: "1", HoldingsLTP: &fallback},
		{Instrument: Instrument{ID: "B", Symbol: "B"}, Quantity: "1", HoldingsLTP: &secondPrice},
	}
	snapshot := Snapshot{HoldingsComplete: true, Holdings: holdings, Quotes: []Quote{{InstrumentID: "A", Price: &firstPrice}}}
	largest = LargestStockConcentration(snapshot)
	if largest == nil || !slices.Equal(largest.Symbols, []string{"A"}) || largest.Value != "10.00" {
		t.Fatalf("market quote must take priority and rank before rounding: %+v", largest)
	}

	firstPrice = secondPrice
	largest = LargestStockConcentration(snapshot)
	if largest == nil || !slices.Equal(largest.Symbols, []string{"A", "B"}) || largest.Percent != "50.0" {
		t.Fatalf("equal positions must be shown together: %+v", largest)
	}

	snapshot.HoldingsComplete = false
	if LargestStockConcentration(snapshot) != nil {
		t.Fatal("incomplete holdings must not be reported as a complete concentration")
	}
	snapshot.HoldingsComplete = true
	holdings[1].HoldingsLTP = nil
	if LargestStockConcentration(snapshot) != nil {
		t.Fatal("missing price must not be treated as zero")
	}
	firstPrice, holdings[1].HoldingsLTP = zero, &zero
	if LargestStockConcentration(snapshot) != nil || LargestStockConcentration(Snapshot{HoldingsComplete: true}) != nil {
		t.Fatal("zero or empty portfolios have no largest share of value")
	}
}
