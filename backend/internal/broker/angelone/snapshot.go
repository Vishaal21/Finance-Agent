package angelone

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"

	"portfoliolens/backend/internal/broker"
	"portfoliolens/backend/internal/portfolio"
)

var _ broker.Session = (*Session)(nil)

var (
	decimalPattern       = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)
	signedDecimalPattern = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`)
	tokenPattern         = regexp.MustCompile(`^[0-9]+$`)
	isinPattern          = regexp.MustCompile(`^IN[A-Z0-9]{9}[0-9]$`)
	indiaTime            = time.FixedZone("IST", 5*3600+30*60)
)

type stockKey struct {
	exchange, token string
}

type brokerHolding struct {
	Exchange   string          `json:"exchange"`
	Symbol     string          `json:"tradingsymbol"`
	Token      json.Number     `json:"symboltoken"`
	ISIN       string          `json:"isin"`
	Product    string          `json:"product"`
	Quantity   json.RawMessage `json:"quantity"`
	Cost       json.RawMessage `json:"averageprice"`
	LTP        json.RawMessage `json:"ltp"`
	PnL        json.RawMessage `json:"profitandloss"`
	PnLPercent json.RawMessage `json:"pnlpercentage"`
}

func (s *Session) FetchSnapshot(ctx context.Context) (portfolio.Snapshot, error) {
	raw, err := s.client.request(ctx, http.MethodGet, holdingsPath, s.config, s.token, nil)
	if err != nil {
		return portfolio.Snapshot{}, err
	}
	var data struct {
		Holdings []brokerHolding `json:"holdings"`
		Total    struct {
			PnL      json.RawMessage `json:"totalprofitandloss"`
			Percent  json.RawMessage `json:"totalpnlpercentage"`
			Invested json.RawMessage `json:"totalinvvalue"`
		} `json:"totalholding"`
	}
	if json.Unmarshal(raw, &data) != nil || data.Holdings == nil {
		return portfolio.Snapshot{}, broker.ErrInvalidHoldings
	}

	snapshot := portfolio.Snapshot{
		Origin: "live", Provider: "angel-one", HoldingsComplete: true,
		Holdings: []portfolio.Holding{}, Quotes: []portfolio.Quote{},
	}
	ids := make(map[stockKey]string)
	seen := make(map[string]bool)
	keys := make([]stockKey, 0, len(data.Holdings))
	for _, row := range data.Holdings {
		// The delivery holdings endpoint documents equity rows. Exclude explicitly
		// identified fund units and non-cash segments if they are present.
		switch row.Exchange {
		case "NFO", "BFO", "MCX", "CDS", "NCDEX":
			continue
		}
		if strings.HasPrefix(row.ISIN, "INF") {
			continue
		}
		key := stockKey{row.Exchange, row.Token.String()}
		qty := parseDecimal(row.Quantity)
		cost := parseDecimal(row.Cost)
		if (row.Exchange != "NSE" && row.Exchange != "BSE") || row.Product != "DELIVERY" ||
			strings.TrimSpace(row.Symbol) == "" || !isinPattern.MatchString(row.ISIN) ||
			!tokenPattern.MatchString(key.token) || qty == nil ||
			(cost == nil && len(row.Cost) != 0 && string(row.Cost) != "null") ||
			seen[row.ISIN] || ids[key] != "" {
			return portfolio.Snapshot{}, broker.ErrInvalidHoldings
		}
		seen[row.ISIN] = true
		ids[key] = row.ISIN
		keys = append(keys, key)
		snapshot.Holdings = append(snapshot.Holdings, portfolio.Holding{
			Instrument: portfolio.Instrument{ID: row.ISIN, Symbol: row.Symbol, Exchange: row.Exchange},
			Quantity:   *qty, AverageCost: cost,
			HoldingsLTP:        parseDecimal(row.LTP),
			ReportedPnL:        decimalMatching(row.PnL, signedDecimalPattern),
			ReportedPnLPercent: decimalMatching(row.PnLPercent, signedDecimalPattern),
		})
	}

	// Account-wide totals apply to the equity view only when no rows were filtered out.
	if len(snapshot.Holdings) > 0 && len(snapshot.Holdings) == len(data.Holdings) {
		snapshot.ReportedTotalPnL = decimalMatching(data.Total.PnL, signedDecimalPattern)
		if invested := parseDecimal(data.Total.Invested); invested != nil && strings.Trim(string(*invested), "0.") != "" {
			snapshot.ReportedTotalPnLPercent = decimalMatching(data.Total.Percent, signedDecimalPattern)
		}
	}

	const batchSize = 50
	for start := 0; start < len(keys); start += batchSize {
		batch := keys[start:min(start+batchSize, len(keys))]
		quotes, err := s.fetchQuotes(ctx, batch, ids)
		if err != nil {
			return portfolio.Snapshot{}, err
		}
		snapshot.Quotes = append(snapshot.Quotes, quotes...)
	}
	snapshot.CapturedAt = time.Now().UTC()
	for i := range snapshot.Quotes {
		quote := &snapshot.Quotes[i]
		if quote.ObservedAt != nil && quote.ObservedAt.After(snapshot.CapturedAt) {
			quote.ObservedAt = nil
		}
	}
	return snapshot, nil
}

func (s *Session) fetchQuotes(ctx context.Context, batch []stockKey, ids map[stockKey]string) ([]portfolio.Quote, error) {
	request := struct {
		Mode           string              `json:"mode"`
		ExchangeTokens map[string][]string `json:"exchangeTokens"`
	}{Mode: "FULL", ExchangeTokens: make(map[string][]string)}
	requested := make(map[stockKey]bool, len(batch))
	for _, key := range batch {
		request.ExchangeTokens[key.exchange] = append(request.ExchangeTokens[key.exchange], key.token)
		requested[key] = true
	}
	if err := s.client.waitForQuoteSlot(ctx); err != nil {
		return nil, broker.ErrBroker
	}
	raw, err := s.client.request(ctx, http.MethodPost, quotePath, s.config, s.token, request)
	if err != nil {
		return nil, err
	}
	var data struct {
		Fetched []struct {
			Exchange string          `json:"exchange"`
			Token    json.Number     `json:"symbolToken"`
			Price    json.RawMessage `json:"ltp"`
			Close    json.RawMessage `json:"close"`
			Time     json.RawMessage `json:"exchTradeTime"`
		} `json:"fetched"`
	}
	if json.Unmarshal(raw, &data) != nil || data.Fetched == nil {
		return nil, broker.ErrBroker
	}
	quotes := make([]portfolio.Quote, 0, len(data.Fetched))
	seen := make(map[stockKey]bool, len(data.Fetched))
	for _, row := range data.Fetched {
		key := stockKey{row.Exchange, row.Token.String()}
		if !requested[key] || seen[key] {
			return nil, broker.ErrBroker
		}
		seen[key] = true
		if price := parseDecimal(row.Price); price != nil {
			quotes = append(quotes, portfolio.Quote{
				InstrumentID: ids[key], Price: price, ObservedAt: tradeTime(row.Time),
				PreviousClose: parseDecimal(row.Close),
			})
		}
	}
	return quotes, nil
}

func parseDecimal(raw json.RawMessage) *portfolio.Decimal {
	return decimalMatching(raw, decimalPattern)
}

func decimalMatching(raw json.RawMessage, pattern *regexp.Regexp) *portfolio.Decimal {
	value := string(raw)
	if strings.HasPrefix(value, `"`) && json.Unmarshal(raw, &value) != nil {
		return nil
	}
	if !pattern.MatchString(value) {
		return nil
	}
	decimal := portfolio.Decimal(value)
	return &decimal
}

func tradeTime(raw json.RawMessage) *time.Time {
	var value string
	if json.Unmarshal(raw, &value) != nil {
		return nil
	}
	parsed, err := time.ParseInLocation("02-Jan-2006 15:04:05", value, indiaTime)
	if err != nil || parsed.Year() < 1970 {
		return nil
	}
	observed := parsed.UTC()
	return &observed
}
