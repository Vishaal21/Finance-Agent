package angelone

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"portfoliolens/backend/internal/broker"
	"portfoliolens/backend/internal/portfolio"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func response(status int, body string) (*http.Response, error) {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func fakeClient(t *testing.T, serve transportFunc) *Client {
	t.Helper()
	client := NewClient(Config{"synthetic-app", "192.0.2.1", "198.51.100.1", "02:00:00:00:00:01"})
	client.quoteInterval = 0
	client.http.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "apiconnect.angelone.in" || r.URL.Scheme != "https" ||
			r.Header.Get("X-PrivateKey") != "synthetic-app" ||
			r.Header.Get("X-ClientLocalIP") != "192.0.2.1" ||
			r.Header.Get("X-ClientPublicIP") != "198.51.100.1" ||
			r.Header.Get("X-MACAddress") != "02:00:00:00:00:01" ||
			r.Header.Get("X-UserType") != "USER" || r.Header.Get("X-SourceID") != "WEB" {
			t.Fatal("unexpected broker request headers or destination")
		}
		if r.URL.Path == loginPath {
			var login Login
			if r.Method != "POST" || r.Header.Get("Authorization") != "" ||
				json.NewDecoder(r.Body).Decode(&login) != nil ||
				login != (Login{"SYNTHETIC", "0123", "012345"}) {
				t.Fatal("unexpected login request")
			}
		} else if r.Header.Get("Authorization") != "Bearer synthetic-session" {
			t.Fatal("missing access token")
		}
		return serve(r)
	})
	return client
}

const (
	loginOK = `{"status":true,"data":{"jwtToken":"synthetic-session","refreshToken":"synthetic-renewal"}}`
	rowA    = `{"exchange":"NSE","tradingsymbol":"FICTION-A","isin":"INE000A01010","product":"DELIVERY","symboltoken":"121","quantity":0,"averageprice":"12.3400","t1quantity":5,"ltp":999,"profitandloss":0,"pnlpercentage":0}`
	rowB    = `{"exchange":"BSE","tradingsymbol":"FICTION-B","isin":"INE000B01017","product":"DELIVERY","symboltoken":121,"quantity":"7","averageprice":null,"ltp":999,"profitandloss":-81.123456789,"pnlpercentage":"-1.2500"}`
	rowC    = `{"exchange":"NSE","tradingsymbol":"FICTION-C","isin":"INE000C01014","product":"DELIVERY","symboltoken":"122","quantity":2,"profitandloss":null,"pnlpercentage":"unavailable"}`
)

func holdings(rows string) string {
	return `{"status":true,"data":{"holdings":[` + rows + `]}}`
}

func TestReportedTotals(t *testing.T) {
	for _, tc := range []struct{ name, rows, invested, wantPnL, wantPercent string }{
		{"all equity", rowB, "100.25", "-1.235", "-1.23"},
		{"zero cost", rowA, "0.00", "-1.235", ""},
		{"missing cost", rowB, "null", "-1.235", ""},
		{"filtered fund", rowB + `,{"isin":"INF000000001"}`, "100", "", ""},
		{"empty", "", "0", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := fakeClient(t, func(r *http.Request) (*http.Response, error) {
				switch r.URL.Path {
				case loginPath:
					return response(200, loginOK)
				case holdingsPath:
					body := fmt.Sprintf(`{"status":true,"data":{"holdings":[%s],"totalholding":{"totalprofitandloss":-1.235,"totalpnlpercentage":"-1.23","totalinvvalue":%s}}}`, tc.rows, tc.invested)
					return response(200, body)
				case quotePath:
					return response(200, `{"status":true,"data":{"fetched":[]}}`)
				default:
					t.Fatal("unexpected request")
					return nil, nil
				}
			})
			ctx := context.Background()
			session, err := client.Connect(ctx, Login{"SYNTHETIC", "0123", "012345"})
			if err != nil {
				t.Fatal(err)
			}
			snapshot, err := session.FetchSnapshot(ctx)
			if err != nil {
				t.Fatal(err)
			}
			for i, got := range []*portfolio.Decimal{snapshot.ReportedTotalPnL, snapshot.ReportedTotalPnLPercent} {
				want := []string{tc.wantPnL, tc.wantPercent}[i]
				if (got == nil && want != "") || (got != nil && string(*got) != want) {
					t.Fatalf("unexpected total field %d", i)
				}
			}
		})
	}
}

func TestFetchSnapshotMapsExactValuesAndTimes(t *testing.T) {
	client := fakeClient(t, func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case loginPath:
			return response(200, loginOK)
		case holdingsPath:
			if r.Method != "GET" {
				t.Fatal("expected GET holdings")
			}
			return response(200, holdings(strings.Join([]string{rowA, rowB, rowC,
				`{"exchange":"NSE","isin":"INF000000001"}`, `{"exchange":"NFO"}`}, ",")))
		case quotePath:
			var payload struct {
				Mode           string
				ExchangeTokens map[string][]string
			}
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&payload) != nil ||
				payload.Mode != "FULL" || !reflect.DeepEqual(payload.ExchangeTokens, map[string][]string{"NSE": {"121", "122"}, "BSE": {"121"}}) {
				t.Fatal("wrong quote request")
			}
			return response(200, `{"success":true,"data":{"fetched":[
				{"exchange":"BSE","symbolToken":"121","ltp":0,"exchTradeTime":"bad time"},
				{"exchange":"NSE","symbolToken":121,"ltp":9876543210.123456789,"exchTradeTime":"21-Jun-2023 10:46:09","exchFeedTime":"21-Jun-2023 10:46:10"}
			],"unfetched":[{"exchange":"NSE","symbolToken":"122"}]}}`)
		case logoutPath:
			var body struct {
				ClientCode string `json:"clientcode"`
			}
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&body) != nil || body.ClientCode != "SYNTHETIC" {
				t.Fatal("wrong logout request")
			}
			return response(200, `{"status":true}`)
		default:
			t.Fatal("unexpected request")
			return nil, nil
		}
	})
	ctx := context.Background()
	session, err := client.Connect(ctx, Login{"SYNTHETIC", "0123", "012345"})
	if err != nil {
		t.Fatal(err)
	}
	before := time.Now()
	snapshot, err := session.FetchSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Origin != "live" || snapshot.Provider != "angel-one" || !snapshot.HoldingsComplete ||
		snapshot.CapturedAt.Before(before) || len(snapshot.Holdings) != 3 || len(snapshot.Quotes) != 2 {
		t.Fatal("wrong snapshot source, capture time or coverage")
	}
	a, b := snapshot.Holdings[0], snapshot.Holdings[1]
	if a.Instrument.ID != "INE000A01010" || a.Instrument.Symbol != "FICTION-A" || a.Quantity != "0" ||
		a.AverageCost == nil || *a.AverageCost != "12.3400" || b.Quantity != "7" || b.AverageCost != nil {
		t.Fatal("wrong holdings mapping")
	}
	qB, qA := snapshot.Quotes[0], snapshot.Quotes[1]
	c := snapshot.Holdings[2]
	if a.HoldingsLTP == nil || *a.HoldingsLTP != "999" ||
		a.ReportedPnL == nil || *a.ReportedPnL != "0" || a.ReportedPnLPercent == nil || *a.ReportedPnLPercent != "0" ||
		b.ReportedPnL == nil || *b.ReportedPnL != "-81.123456789" || b.ReportedPnLPercent == nil || *b.ReportedPnLPercent != "-1.2500" ||
		c.HoldingsLTP != nil || c.ReportedPnL != nil || c.ReportedPnLPercent != nil {
		t.Fatal("wrong broker-reported holding values")
	}
	if qB.InstrumentID != b.Instrument.ID || qB.Price == nil || *qB.Price != "0" || qB.ObservedAt != nil ||
		qA.InstrumentID != a.Instrument.ID || qA.Price == nil || *qA.Price != "9876543210.123456789" ||
		qA.ObservedAt == nil || !qA.ObservedAt.Equal(time.Date(2023, 6, 21, 5, 16, 9, 0, time.UTC)) {
		t.Fatal("wrong quote mapping")
	}
	if err := session.Logout(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestSnapshotFailuresAndEmptyHoldings(t *testing.T) {
	for _, tc := range []struct {
		name, holdingBody, quoteBody string
		err                          error
	}{
		{"explicit empty", holdings(""), "", nil},
		{"missing list", `{"status":true,"data":{}}`, "", broker.ErrInvalidHoldings},
		{"null list", `{"status":true,"data":{"holdings":null}}`, "", broker.ErrInvalidHoldings},
		{"null row", holdings("null"), "", broker.ErrInvalidHoldings},
		{"negative quantity", holdings(strings.Replace(rowA, `"quantity":0`, `"quantity":-2`, 1)), "", broker.ErrInvalidHoldings},
		{"invalid cost", holdings(strings.Replace(rowA, `"12.3400"`, `"bad"`, 1)), "", broker.ErrInvalidHoldings},
		{"duplicate ID", holdings(rowA + "," + strings.Replace(rowB, "INE000B01017", "INE000A01010", 1)), "", broker.ErrInvalidHoldings},
		{"duplicate stock token", holdings(rowA + "," + strings.Replace(rowC, `"122"`, `"121"`, 1)), "", broker.ErrInvalidHoldings},
		{"expired holdings", `{"success":false,"errorCode":"AG8002"}`, "", broker.ErrExpired},
		{"holding not found error", `{"status":false,"errorcode":"AB1015","data":[]}`, "", broker.ErrBroker},
		{"broker failure", `{"status":false,"message":"synthetic private body"}`, "", broker.ErrBroker},
		{"expired quotes", holdings(rowA), `{"status":false,"errorcode":"AB1010"}`, broker.ErrExpired},
		{"invalid quote envelope", holdings(rowA), `{"status":true,"data":null}`, broker.ErrBroker},
		{"unrequested quote", holdings(rowA), `{"status":true,"data":{"fetched":[{"exchange":"BSE","symbolToken":"121","ltp":2}]}}`, broker.ErrBroker},
		{"missing price", holdings(rowA), `{"status":true,"data":{"fetched":[{"exchange":"NSE","symbolToken":"121","ltp":null}]}}`, nil},
		{"all quotes unavailable", holdings(rowA), `{"status":true,"data":{"fetched":[],"unfetched":[{"exchange":"NSE","symbolToken":"121"}]}}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := fakeClient(t, func(r *http.Request) (*http.Response, error) {
				switch r.URL.Path {
				case loginPath:
					return response(200, loginOK)
				case holdingsPath:
					return response(200, tc.holdingBody)
				case quotePath:
					if tc.quoteBody != "" {
						return response(200, tc.quoteBody)
					}
				}
				t.Fatal("unexpected request")
				return nil, nil
			})
			ctx := context.Background()
			session, err := client.Connect(ctx, Login{"SYNTHETIC", "0123", "012345"})
			if err != nil {
				t.Fatal(err)
			}
			snapshot, err := session.FetchSnapshot(ctx)
			if !errors.Is(err, tc.err) || (err != nil && strings.Contains(err.Error(), "synthetic private body")) {
				t.Fatalf("unexpected error: %v", err)
			}
			if err != nil && !snapshot.CapturedAt.IsZero() {
				t.Fatal("failed fetch returned a snapshot")
			}
			if err == nil && (snapshot.Holdings == nil || !snapshot.HoldingsComplete || len(snapshot.Quotes) != 0) {
				t.Fatal("wrong coverage")
			}
		})
	}
}

func TestSetupLoginAndRedirect(t *testing.T) {
	ctx := context.Background()
	login := Login{"SYNTHETIC", "0123", "012345"}
	if _, err := NewClient(Config{}).Connect(ctx, login); !errors.Is(err, broker.ErrSetup) {
		t.Fatal("missing configuration should be distinguished")
	}
	client := fakeClient(t, func(r *http.Request) (*http.Response, error) {
		return response(200, `{"status":false,"errorCode":"AB1050","message":"synthetic private body"}`)
	})
	if _, err := client.Connect(ctx, login); err != broker.ErrLogin {
		t.Fatal("login rejection should be sanitized")
	}
	client = fakeClient(t, func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: 307, Header: http.Header{"Location": {"https://example.test/other"}},
			Body: io.NopCloser(strings.NewReader("")),
		}, nil
	})
	if _, err := client.Connect(ctx, login); err != broker.ErrBroker {
		t.Fatal("redirect should be refused")
	}
}

func TestQuoteBatchLimit(t *testing.T) {
	var rows []string
	for i := 0; i < 51; i++ {
		rows = append(rows, fmt.Sprintf(`{"exchange":"NSE","product":"DELIVERY","tradingsymbol":"FICTION-%d","isin":"INE000A0%04d","symboltoken":"%d","quantity":1}`, i, i, 100+i))
	}
	var sizes []int
	client := fakeClient(t, func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case loginPath:
			return response(200, loginOK)
		case holdingsPath:
			return response(200, holdings(strings.Join(rows, ",")))
		case quotePath:
			var payload struct{ ExchangeTokens map[string][]string }
			if json.NewDecoder(r.Body).Decode(&payload) != nil {
				t.Fatal("expected exchange tokens")
			}
			sizes = append(sizes, len(payload.ExchangeTokens["NSE"]))
			return response(200, `{"status":true,"data":{"fetched":[]}}`)
		}
		t.Fatal("unexpected request")
		return nil, nil
	})
	ctx := context.Background()
	session, err := client.Connect(ctx, Login{"SYNTHETIC", "0123", "012345"})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := session.FetchSnapshot(ctx)
	if err != nil || len(snapshot.Holdings) != 51 || !reflect.DeepEqual(sizes, []int{50, 1}) {
		t.Fatal("quote batches should respect the 50-symbol limit")
	}
}

func TestSavedSetupUsesBackendNetworkSettings(t *testing.T) {
	client := fakeClient(t, func(r *http.Request) (*http.Response, error) {
		return response(200, loginOK)
	})
	_, err := client.ConnectWithSetup(context.Background(), Login{"SYNTHETIC", "0123", "012345"}, Config{
		APIKey: "synthetic-app", LocalIP: "192.0.2.99", PublicIP: "198.51.100.99", MACAddress: "02:00:00:00:00:99",
	})
	if err != nil {
		t.Fatal(err)
	}
}
