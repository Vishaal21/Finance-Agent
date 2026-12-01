package angelone

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"

	"portfoliolens/backend/internal/broker"
)

const searchScripPath = "/rest/secure/angelbroking/order/v1/searchScrip"

var (
	tradingSymbol   = regexp.MustCompile(`^[A-Z0-9][A-Z0-9&_-]{0,23}$`)
	nseEquitySeries = regexp.MustCompile(`-(?:EQ|BE|BZ|SM|ST|SZ)$`)
	bseCode         = regexp.MustCompile(`^\d{6}$`)
)

var _ broker.EquityPrices = (*Session)(nil)

func (s *Session) FetchEquityQuote(ctx context.Context, exchange, symbol string) (broker.EquityQuote, error) {
	if (exchange != "NSE" && exchange != "BSE") || !tradingSymbol.MatchString(symbol) {
		return broker.EquityQuote{}, broker.ErrInstrument
	}
	if err := s.client.waitForQuoteSlot(ctx); err != nil {
		return broker.EquityQuote{}, err
	}
	search := struct {
		Exchange string `json:"exchange"`
		Symbol   string `json:"searchscrip"`
	}{exchange, symbol}
	raw, err := s.client.request(ctx, http.MethodPost, searchScripPath, s.config, s.token, search)
	if err != nil {
		return broker.EquityQuote{}, err
	}
	var rows []struct {
		Exchange string      `json:"exchange"`
		Symbol   string      `json:"tradingsymbol"`
		Token    json.Number `json:"symboltoken"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		return broker.EquityQuote{}, broker.ErrBroker
	}
	matched := ""
	var key stockKey
	want := symbol
	if exchange == "NSE" && !nseEquitySeries.MatchString(symbol) {
		want += "-EQ"
	}
	isCode := exchange == "BSE" && bseCode.MatchString(symbol)
	for _, row := range rows {
		token := row.Token.String()
		if row.Exchange != exchange || !tradingSymbol.MatchString(row.Symbol) || !tokenPattern.MatchString(token) {
			continue
		}
		if isCode && token == symbol || !isCode && row.Symbol == want {
			if matched != "" {
				return broker.EquityQuote{}, broker.ErrInstrument
			}
			matched, key = row.Symbol, stockKey{exchange: exchange, token: token}
		}
	}
	if matched == "" {
		return broker.EquityQuote{}, broker.ErrInstrument
	}
	quotes, err := s.fetchQuotes(ctx, []stockKey{key}, map[stockKey]string{key: matched})
	if err != nil {
		return broker.EquityQuote{}, err
	}
	if len(quotes) != 1 {
		return broker.EquityQuote{}, broker.ErrBroker
	}
	return broker.EquityQuote{Exchange: exchange, Symbol: matched, Quote: quotes[0]}, nil
}
