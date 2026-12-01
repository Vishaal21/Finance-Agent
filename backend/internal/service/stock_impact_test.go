package service

import (
	"context"
	"strings"
	"testing"

	"portfoliolens/backend/internal/portfolio"
)

const stockImpactScreenshotQuestion = "Okay, and how will this impact on my portfolio?"

func TestStockImpactUsesPreviousCompanyAndCheckedExposure(t *testing.T) {
	snapshot := portfolio.ExampleSnapshot()
	snapshot.Holdings[1].Instrument.Symbol = "VBL-EQ"
	view := func() ConnectionView { return ConnectionView{Snapshot: &snapshot} }
	input := QuestionInput{Question: stockImpactScreenshotQuestion, PreviousSymbol: "VARUN BEVERAGES", Voice: true}
	q := NewQuestions(NewResearch(), nil)
	news := directQuestion(QuestionInput{Question: "Okay, and any story on Varun beverages?"})
	if news.Tool != "research" || canonicalStockName(news.Symbol) != "VBL" {
		t.Fatalf("the news turn must identify Varun Beverages: %+v", news)
	}

	for _, call := range []groqToolCall{
		modelToolCall("one", "get_exposure", `{"group_by":"stock"}`),
		modelToolCall("two", "conversation_help", `{"action":"clarify"}`),
	} {
		tool, ok := requestedQuestionTool(call, input)
		if !ok || tool.Tool != "stock_impact" || tool.Symbol != "VBL" {
			t.Fatalf("expected the last company to reach exposure: %+v, %v", tool, ok)
		}
	}
	reply, err := q.Answer(context.Background(), input, view)
	if err != nil || reply.StockSymbol != "NSE:VBL" || reply.Snapshot == nil ||
		!strings.Contains(reply.VoiceResponse, "₹4,108.80") || !strings.Contains(reply.VoiceResponse, "23.45%") ||
		!strings.Contains(reply.VoiceResponse, "whether the stock will rise or fall") ||
		len(reply.VoiceResponse) >= len(reply.Answer) {
		t.Fatalf("expected checked position and explicit uncertainty: %+v, %v", reply, err)
	}
	snapshot.HoldingsComplete = false
	reply, err = q.Answer(context.Background(), input, view)
	if err != nil || !strings.Contains(reply.Answer, "₹4,108.80") || !strings.Contains(reply.Answer, "can’t verify its share") ||
		strings.Contains(reply.Answer, "23.45%") {
		t.Fatalf("incomplete holdings must not claim a portfolio weight: %+v, %v", reply, err)
	}
	snapshot.Holdings[1].Instrument.Symbol = "INDWIND"
	reply, err = q.Answer(context.Background(), input, view)
	if err != nil || !strings.Contains(reply.Answer, "can’t verify whether you hold") {
		t.Fatalf("incomplete holdings must not rule out a position: %+v, %v", reply, err)
	}
	snapshot.HoldingsComplete = true
	reply, err = q.Answer(context.Background(), input, view)
	if err != nil || !strings.Contains(reply.Answer, "don’t see a direct Varun Beverages holding") {
		t.Fatalf("expected no match in a complete equity snapshot: %+v, %v", reply, err)
	}
}

func TestStockImpactWithoutCompanyAsksForIt(t *testing.T) {
	q := NewQuestions(NewResearch(), nil)
	reply, err := q.Answer(context.Background(), QuestionInput{Question: "What does this mean for my holdings?"}, nil)
	if err != nil || !strings.Contains(reply.Answer, "Which company’s news") || reply.StockSymbol != "" {
		t.Fatalf("expected a specific clarification: %+v, %v", reply, err)
	}
}
