package portfolio

import "testing"

func TestCalculateValuation(t *testing.T) {
	decimal := func(value Decimal) *Decimal { return &value }
	stock := func(id string, quantity Decimal, cost, price *Decimal) Holding {
		return Holding{Instrument: Instrument{ID: id}, Quantity: quantity, AverageCost: cost, HoldingsLTP: price}
	}
	assertValue := func(t *testing.T, got *Decimal, want string) {
		t.Helper()
		if got == nil && want == "" || got != nil && string(*got) == want {
			return
		}
		if got == nil {
			t.Fatalf("value unavailable, want %s", want)
		}
		t.Fatalf("got %s, want %s", *got, want)
	}

	t.Run("fictional stocks and quote preference", func(t *testing.T) {
		got := CalculateValuation(Snapshot{HoldingsComplete: true, Holdings: []Holding{
			stock("ARBOR", "18", decimal("690"), decimal("750")),
			stock("INDWIND", "32", decimal("150"), decimal("128.40")),
		}, Quotes: []Quote{{InstrumentID: "ARBOR", Price: decimal("745.20")}}})
		assertValue(t, got.Positions["ARBOR"].InvestedCost, "12420.00")
		assertValue(t, got.Positions["ARBOR"].CurrentValue, "13413.60")
		assertValue(t, got.Positions["INDWIND"].InvestedCost, "4800.00")
		assertValue(t, got.Positions["INDWIND"].CurrentValue, "4108.80")
		assertValue(t, got.InvestedCost.Amount, "17220.00")
		assertValue(t, got.CurrentValue.Amount, "17522.40")
		if got.InvestedCost.Partial || got.CurrentValue.Partial {
			t.Fatal("expected complete totals")
		}
	})

	t.Run("independent partial totals and half-up rounding", func(t *testing.T) {
		got := CalculateValuation(Snapshot{HoldingsComplete: true, Holdings: []Holding{
			stock("cost", "1", decimal("9007199254740993.005"), nil),
			stock("price", "1", nil, decimal("0.005")),
			stock("both", "0.5", decimal("0.01"), decimal("0.01")),
			stock("zero", "0", decimal("9"), decimal("8")),
		}})
		assertValue(t, got.Positions["cost"].CurrentValue, "")
		assertValue(t, got.Positions["price"].InvestedCost, "")
		assertValue(t, got.Positions["price"].CurrentValue, "0.01")
		assertValue(t, got.Positions["zero"].CurrentValue, "0.00")
		assertValue(t, got.InvestedCost.Amount, "9007199254740993.01")
		assertValue(t, got.CurrentValue.Amount, "0.01")
		if !got.InvestedCost.Partial || !got.CurrentValue.Partial {
			t.Fatal("expected separately computed partial totals")
		}
	})

	t.Run("missing and invalid inputs", func(t *testing.T) {
		got := CalculateValuation(Snapshot{HoldingsComplete: true, Holdings: []Holding{
			stock("missing", "0", nil, nil),
			stock("invalid", "1/2", decimal("1"), decimal("1")),
		}})
		assertValue(t, got.InvestedCost.Amount, "")
		assertValue(t, got.CurrentValue.Amount, "")
	})

	t.Run("empty list and incomplete scope", func(t *testing.T) {
		got := CalculateValuation(Snapshot{HoldingsComplete: true})
		assertValue(t, got.InvestedCost.Amount, "0.00")
		assertValue(t, got.CurrentValue.Amount, "0.00")
		assertValue(t, CalculateValuation(Snapshot{}).InvestedCost.Amount, "")
		got = CalculateValuation(Snapshot{Holdings: []Holding{stock("known", "2", decimal("0"), decimal("3"))}})
		if !got.InvestedCost.Partial || !got.CurrentValue.Partial {
			t.Fatal("expected partial totals for an incomplete list")
		}
		assertValue(t, got.InvestedCost.Amount, "0.00")
		assertValue(t, got.CurrentValue.Amount, "6.00")
	})
}
