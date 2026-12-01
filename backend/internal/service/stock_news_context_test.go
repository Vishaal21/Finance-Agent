package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"portfoliolens/backend/internal/portfolio"
)

const misheardNewsQuestion = "Okay, can you tell me what is the latest news on warm beverages today?"

func TestHeldCompanyContextAndNewsConfirmation(t *testing.T) {
	snapshot := portfolio.ExampleSnapshot()
	snapshot.Holdings[0].Instrument.Symbol = "VBL-EQ"
	snapshot.Holdings[0].Instrument.ID = "private-instrument-id"
	snapshot.Holdings[0].Quantity = "314159"
	view := func() ConnectionView { return ConnectionView{Snapshot: &snapshot} }

	var fetches atomic.Int32
	research := NewResearch()
	research.client.Transport = researchTransport(func(req *http.Request) (*http.Response, error) {
		fetches.Add(1)
		rss := `<rss><channel></channel></rss>`
		if req.URL.String() == nseAnnouncementsFeed {
			rss = `<rss><channel><item><title>Varun Beverages Limited</title>
			<link>https://nsearchives.nseindia.com/corporate/fixture.pdf</link>
			<pubDate>05-Jan-2026 10:00:00</pubDate>
			<description>Varun Beverages Limited filed a fixture disclosure. |SUBJECT: Disclosure</description>
			</item></channel></rss>`
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(rss))}, nil
	})
	model := NewGroq("fixture-key")
	var modelCalls int
	model.client.Transport = researchTransport(func(req *http.Request) (*http.Response, error) {
		modelCalls++
		var payload struct{ Messages []groqMessage }
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		data := payload.Messages[1].Content
		if !strings.Contains(data, "warm beverages") ||
			!strings.Contains(data, `"symbol":"VBL","exchange":"NSE","name":"Varun Beverages"`) ||
			strings.Contains(data, "314159") || strings.Contains(data, "private-instrument-id") || strings.Contains(data, "745.20") {
			t.Fatalf("expected only verified listing identities alongside the question: %s", data)
		}
		return modelReply(t, groqMessage{ToolCalls: []groqToolCall{
			modelToolCall("match", "suggest_news_stock", `{"symbol":"NSE:VBL","date":"2026-01-05"}`),
		}}), nil
	})

	q := NewQuestions(research, model)
	text := strings.ReplaceAll(misheardNewsQuestion, " today", " on 2026-01-05")
	ctx := context.Background()
	reply, err := q.Answer(ctx, QuestionInput{Question: text, Voice: true}, view)
	if err != nil || fetches.Load() != 0 || modelCalls != 1 || reply.Research != nil || reply.StockSymbol != "" ||
		reply.NewsConfirmation == nil || reply.NewsConfirmation.Symbol != "NSE:VBL" || reply.NewsConfirmation.Date != "2026-01-05" ||
		!strings.Contains(reply.Answer, "Did you mean Varun Beverages, VBL") {
		t.Fatalf("expected confirmation, no public news lookup: %+v, %v", reply, err)
	}
	pending := reply.NewsConfirmation
	rejected, err := q.Answer(ctx, QuestionInput{Question: "No", NewsConfirmation: pending}, view)
	if err != nil || fetches.Load() != 0 || rejected.NewsConfirmation != nil || !strings.Contains(rejected.Answer, "Which company") {
		t.Fatalf("declining a suggestion must not fetch news: %+v, %v", rejected, err)
	}
	confirmed, err := q.Answer(ctx, QuestionInput{Question: "Yes, please.", NewsConfirmation: pending}, view)
	if err != nil || fetches.Load() == 0 || modelCalls != 1 || confirmed.NewsConfirmation != nil || confirmed.StockSymbol != "NSE:VBL" ||
		confirmed.Research == nil || confirmed.Research.FromDate != "2026-01-05" || len(confirmed.Research.Evidence) != 1 {
		t.Fatalf("expected confirmation to fetch the original requested news: %+v, %v", confirmed, err)
	}
	count := fetches.Load()
	snapshot.Holdings = snapshot.Holdings[1:]
	reply, err = q.Answer(ctx, QuestionInput{Question: "yes", NewsConfirmation: pending}, view)
	if err != nil || fetches.Load() != count || !strings.Contains(reply.Answer, "can’t verify that match") {
		t.Fatalf("confirming a no-longer-held listing must not fetch: %+v, %v", reply, err)
	}
}

func TestStockNewsSuggestionChecksMembershipAndKeepsExactNames(t *testing.T) {
	snapshot := portfolio.ExampleSnapshot()
	view := func() ConnectionView { return ConnectionView{Snapshot: &snapshot} }
	input := QuestionInput{Question: misheardNewsQuestion}
	tool, ok := requestedQuestionTool(modelToolCall("one", "get_market_news", `{"symbol":"VBL"}`), input)
	if !ok || tool.Tool != "confirm_news_stock" {
		t.Fatalf("a nonliteral model match must require confirmation: %+v", tool)
	}
	if reply := proposeStockNews(input, tool, view); reply.NewsConfirmation != nil || !strings.Contains(reply.Answer, "Which company") {
		t.Fatalf("a model suggestion outside holdings was accepted: %+v", reply)
	}
	tool, ok = requestedQuestionTool(modelToolCall("two", "get_market_news", `{"symbol":"VBL"}`),
		QuestionInput{Question: "News for Varun Beverages"})
	if !ok || tool.Tool != "research" || tool.Symbol != "VBL" {
		t.Fatalf("an exact company outside holdings should still use public news: %+v", tool)
	}
}
