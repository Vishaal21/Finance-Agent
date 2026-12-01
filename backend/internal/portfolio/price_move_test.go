package portfolio

import (
	"testing"
	"time"
)

func TestMeasureStockPriceMove(t *testing.T) {
	ist := time.FixedZone("IST", 19800)
	now := time.Date(2026, 11, 30, 16, 0, 0, 0, ist)
	timestamp := now.Add(-time.Hour).UTC()
	price, close := Decimal("745.20"), Decimal("750")
	base := Quote{Price: &price, PreviousClose: &close, ObservedAt: &timestamp}
	move := MeasureStockPriceMove(base, now)
	if move == nil || move.Amount != "4.80" || move.Percentage != "0.64" || move.Direction != -1 ||
		move.Price != "745.20" || move.Close != "750.00" || *move.CurrentSharesDifference("18") != "86.40" {
		t.Fatalf("unexpected price comparison: %+v", move)
	}
	if move.CurrentSharesDifference("0") != nil || move.CurrentSharesDifference("not a number") != nil {
		t.Fatal("unusable share counts must be omitted")
	}

	future, outdated := now.Add(time.Minute), now.AddDate(0, 0, -1)
	zero := Decimal("0")
	for _, quote := range []Quote{
		{Price: &price, PreviousClose: nil, ObservedAt: &timestamp},
		{Price: &price, PreviousClose: &zero, ObservedAt: &timestamp},
		{Price: &price, PreviousClose: &close, ObservedAt: nil},
		{Price: &price, PreviousClose: &close, ObservedAt: &future},
		{Price: &price, PreviousClose: &close, ObservedAt: &outdated},
	} {
		if MeasureStockPriceMove(quote, now) != nil {
			t.Fatal("must not compute from an unusable price pair")
		}
	}
	base.Price = &close
	if flat := MeasureStockPriceMove(base, now); flat == nil || flat.Direction != 0 || flat.Percentage != "0.00" {
		t.Fatalf("equal prices must be unchanged: %+v", flat)
	}
}
