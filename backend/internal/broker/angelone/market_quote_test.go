package angelone

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"portfoliolens/backend/internal/broker"
)

func TestFetchEquityQuoteMatchesExchangeAndExactSeries(t *testing.T) {
	for _, test := range []struct {
		exchange, input, result, token, fixtures string
	}{
		{"NSE", "TEST", "TEST-EQ", "51", `[{"exchange":"NSE","tradingsymbol":"TEST-BE","symboltoken":"44"},{"exchange":"BSE","tradingsymbol":"TEST","symboltoken":"51"},{"exchange":"NSE","tradingsymbol":"TEST-EQ","symboltoken":"51"}]`},
		{"NSE", "TEST-BE", "TEST-BE", "44", `[{"exchange":"NSE","tradingsymbol":"TEST-EQ","symboltoken":"51"},{"exchange":"NSE","tradingsymbol":"TEST-BE","symboltoken":"44"}]`},
		{"BSE", "500001", "TESTCORP", "500001", `[{"exchange":"BSE","tradingsymbol":"TESTOTHER","symboltoken":"44"},{"exchange":"BSE","tradingsymbol":"TESTCORP","symboltoken":"500001"}]`},
	} {
		t.Run(test.exchange+"/"+test.input, func(t *testing.T) {
			calls := 0
			token := test.token
			client := fakeClient(t, func(r *http.Request) (*http.Response, error) {
				switch r.URL.Path {
				case loginPath:
					return response(200, loginOK)
				case searchScripPath:
					calls++
					var request struct {
						Exchange string
						Symbol   string `json:"searchscrip"`
					}
					if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&request) != nil || request.Exchange != test.exchange || request.Symbol != test.input {
						t.Fatal("unexpected symbol lookup")
					}
					return response(200, `{"status":true,"data":`+test.fixtures+`}`)
				case quotePath:
					calls++
					var request struct {
						Mode           string
						ExchangeTokens map[string][]string
					}
					if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&request) != nil ||
						request.Mode != "FULL" || len(request.ExchangeTokens[test.exchange]) != 1 || request.ExchangeTokens[test.exchange][0] != token {
						t.Fatal("quote must use the exact resolved token")
					}
					return response(200, `{"status":true,"data":{"fetched":[{"exchange":"`+test.exchange+`","symbolToken":"`+token+`","ltp":"123.456","close":125,"exchTradeTime":"30-Nov-2026 11:14:09"}]}}`)
				default:
					t.Fatalf("unexpected broker request %s", r.URL.Path)
					return nil, nil
				}
			})
			session, err := client.ConnectWithSetup(context.Background(), Login{"SYNTHETIC", "0123", "012345"}, client.cfg)
			if err != nil {
				t.Fatal(err)
			}
			got, err := session.FetchEquityQuote(context.Background(), test.exchange, test.input)
			if err != nil || calls != 2 || got.Exchange != test.exchange || got.Symbol != test.result ||
				got.Quote.Price == nil || *got.Quote.Price != "123.456" || got.Quote.PreviousClose == nil ||
				*got.Quote.PreviousClose != "125" || got.Quote.ObservedAt == nil {
				t.Fatalf("expected same-instrument quote and reference close: %+v, %v", got, err)
			}
		})
	}
}

func TestFetchEquityQuoteRejectsOtherSeriesAndAmbiguity(t *testing.T) {
	for _, matches := range []string{
		`[{"exchange":"NSE","tradingsymbol":"TEST-BE","symboltoken":"12"}]`,
		`[{"exchange":"NSE","tradingsymbol":"TEST-EQ","symboltoken":"12"},{"exchange":"NSE","tradingsymbol":"TEST-EQ","symboltoken":"13"}]`,
	} {
		client := fakeClient(t, func(r *http.Request) (*http.Response, error) {
			if r.URL.Path == loginPath {
				return response(http.StatusOK, loginOK)
			}
			if r.URL.Path != searchScripPath {
				t.Fatal("the adapter must not request a quote for an ambiguous or different listing")
			}
			return response(http.StatusOK, `{"status":true,"data":`+matches+`}`)
		})
		s, _ := client.ConnectWithSetup(context.Background(), Login{"SYNTHETIC", "0123", "012345"}, client.cfg)
		if _, err := s.FetchEquityQuote(context.Background(), "NSE", "TEST"); !errors.Is(err, broker.ErrInstrument) {
			t.Fatalf("expected an exact-match error, got %v", err)
		}
	}
}
