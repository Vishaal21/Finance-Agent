package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"portfoliolens/backend/internal/broker"
	"portfoliolens/backend/internal/portfolio"
)

func TestStockMoveAnswerSeparatesPriceAndEvidence(t *testing.T) {
	q := NewQuestions(NewResearch(), nil)
	ctx := context.Background()
	got, err := q.Answer(ctx, QuestionInput{Question: "How much did ARBOR move today?", Example: true}, nil)
	if err != nil || got.StockSymbol != "NSE:ARBOR" || got.Research != nil ||
		!strings.Contains(got.Answer, "down ₹4.80 (0.64%)") || !strings.Contains(got.Answer, "₹86.40") || got.Snapshot == nil ||
		got.Snapshot.Origin != "demo" || !strings.Contains(got.Answer, "15:30:00 IST") {
		t.Fatalf("unexpected checked stock answer: %+v, %v", got, err)
	}
	spoken, err := q.Answer(ctx, QuestionInput{Question: "How much did ARBOR move to day", Example: true}, nil)
	if err != nil || spoken.StockSymbol != got.StockSymbol || spoken.Answer != got.Answer {
		t.Fatalf("split spoken date should use the same quote: %+v, %v", spoken, err)
	}
	why, err := q.Answer(ctx, QuestionInput{Question: "Why did it move today?", PreviousSymbol: got.StockSymbol, Example: true}, nil)
	if err != nil || why.Research == nil || !why.Research.Demo || len(why.Research.Evidence) != 1 ||
		!strings.Contains(why.Answer, "can’t establish a cause") {
		t.Fatalf("unproved causes must remain separate from sourced context: %+v, %v", why, err)
	}
	yesterday, _ := q.Answer(ctx, QuestionInput{Question: "Why did ARBOR move yesterday?", Example: true}, nil)
	if !strings.Contains(yesterday.Answer, "needs historical prices") || strings.Contains(yesterday.Answer, "₹") {
		t.Fatalf("historical requests must not substitute current prices: %+v", yesterday)
	}
}

type quoteSession struct {
	broker.Session
	quote broker.EquityQuote
	err   error
	calls int
}

func (s *quoteSession) FetchEquityQuote(_ context.Context, exchange, symbol string) (broker.EquityQuote, error) {
	s.calls++
	if exchange != "BSE" || symbol != "500001" {
		return broker.EquityQuote{}, broker.ErrInstrument
	}
	return s.quote, s.err
}

func TestStockQuoteRespectsOwnerAndExpiry(t *testing.T) {
	ctx := context.Background()
	q := NewQuestions(NewResearch(), nil)
	ltp, prior := portfolio.Decimal("121"), portfolio.Decimal("120")
	old := time.Now().AddDate(0, 0, -1)
	session := &quoteSession{quote: broker.EquityQuote{
		Exchange: "BSE", Symbol: "TEST",
		Quote: portfolio.Quote{Price: &ltp, PreviousClose: &prior, ObservedAt: &old},
	}}
	connection := &Connection{owner: "owner", session: session, view: ConnectionView{Connected: true}}
	input := QuestionInput{Question: "Price move for BSE:500001 today"}
	reply, err := q.AnswerForConnection(ctx, input, connection, "another browser")
	if err != nil || session.calls != 0 || !strings.Contains(reply.Answer, "reconnect") {
		t.Fatalf("other browser must not use the quote session: %+v, %v", reply, err)
	}
	reply, err = q.AnswerForConnection(ctx, input, connection, "owner")
	if err != nil || session.calls != 1 || strings.Contains(reply.Answer, "₹") || !strings.Contains(reply.Answer, "dated trade from today") {
		t.Fatalf("an older quote must not be characterized as today's move: %+v, %v", reply, err)
	}
	session.err = broker.ErrExpired
	_, err = connection.equityQuote(ctx, "owner", "BSE", "500001")
	if !errors.Is(err, broker.ErrExpired) || connection.View("owner").Connected {
		t.Fatal("broker expiry from a quote read must close the current session")
	}
}

func TestReliancePerformanceVoiceUsesCheckedListing(t *testing.T) {
	q := NewQuestions(NewResearch(), nil)
	price, previous := portfolio.Decimal("1450"), portfolio.Decimal("1435")
	now := time.Now()
	calls := 0
	lookup := func(_ context.Context, exchange, symbol string) (broker.EquityQuote, error) {
		calls++
		if exchange != "NSE" || symbol != "RELIANCE" {
			t.Fatalf("expected RELIANCE on NSE, got %s:%s", exchange, symbol)
		}
		return broker.EquityQuote{Exchange: exchange, Symbol: symbol,
			Quote: portfolio.Quote{Price: &price, PreviousClose: &previous, ObservedAt: &now}}, nil
	}
	view := func() ConnectionView { return ConnectionView{Connected: true} }
	for _, input := range []QuestionInput{
		{Question: "I want to know how Reliance is performing", Voice: true},
		{Question: "I want to know how Reliance's performing", Voice: true},
		{Question: "How is Reliance Industries performing?"},
		{Question: "Can you tell how RELiance performed today?"},
		{Question: "Can you tell how RELiance performed today?", Voice: true},
	} {
		reply, err := q.answer(context.Background(), input, view, lookup)
		if err != nil || reply.StockSymbol != "NSE:RELIANCE" || !strings.Contains(reply.Answer, "up ₹15.00") || !strings.Contains(reply.VoiceResponse, "up ₹15.00") || reply.VoiceResponse == reply.Answer {
			t.Fatalf("expected checked Reliance quote: %+v, %v", reply, err)
		}
	}

	ambiguous := QuestionInput{Question: "I want to know how the lens performing", Voice: true, VoiceCandidate: "RELIANCE"}
	reply, err := q.answer(context.Background(), ambiguous, view, lookup)
	if err != nil || calls != 5 || !reply.AwaitingStock || reply.SuggestedStock != "RELIANCE" ||
		!strings.Contains(reply.Answer, "Did you mean Reliance Industries") {
		t.Fatalf("an unconfirmed suggestion must not read a quote: %+v (%d calls), %v", reply, calls, err)
	}
	reply, err = q.answer(context.Background(), QuestionInput{
		Question: "yes", Voice: true, AwaitingStock: reply.AwaitingStock, SuggestedStock: reply.SuggestedStock,
	}, view, lookup)
	if err != nil || calls != 6 || reply.StockSymbol != "NSE:RELIANCE" {
		t.Fatalf("confirmed stock should resolve once: %+v (%d calls), %v", reply, calls, err)
	}

	reply, err = q.answer(context.Background(), QuestionInput{
		Question: "How is the lens performing?", Voice: true,
	}, view, lookup)
	if err != nil || calls != 6 || !reply.AwaitingStock || reply.SuggestedStock != "" {
		t.Fatalf("unknown spoken stock should ask for its name: %+v (%d calls), %v", reply, calls, err)
	}
	reply, err = q.answer(context.Background(), QuestionInput{
		Question: "How is the lens performing this month?", Voice: true, VoiceCandidate: "RELIANCE",
	}, view, lookup)
	if err != nil || calls != 6 || reply.AwaitingStock || !strings.Contains(reply.Answer, "needs historical prices") {
		t.Fatalf("stock confirmation must not substitute today's data for a period: %+v (%d calls), %v", reply, calls, err)
	}
}

func TestRelianceVoiceInExampleDoesNotInventPrice(t *testing.T) {
	q := NewQuestions(NewResearch(), nil)
	reply, err := q.Answer(context.Background(), QuestionInput{
		Question: "How is Reliance performing?", Example: true, Voice: true,
	}, nil)
	if err != nil || !strings.Contains(reply.Answer, "fictional example") || strings.Contains(reply.Answer, "₹") {
		t.Fatalf("expected example coverage message: %+v, %v", reply, err)
	}
}
