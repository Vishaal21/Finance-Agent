package service

import (
	"context"
	"strings"
	"testing"

	"portfoliolens/backend/internal/portfolio"
)

func TestPortfolioPerformanceUsesSnapshotWithoutNews(t *testing.T) {
	questions := NewQuestions(NewResearch(), nil)
	for _, question := range []string{"how is my portfolio performing?", "how is my porfolio doing?", "How’s my portfolio doing?", "Am I up or down overall?", "So basically, how is my portfolio performing?"} {
		reply, err := questions.Answer(context.Background(), QuestionInput{Question: question, Example: true}, nil)
		if err != nil || reply.Research != nil || reply.Snapshot == nil || reply.Snapshot.Origin != "demo" {
			t.Fatalf("expected a snapshot reply for %q: %+v, %v", question, reply, err)
		}
		for _, want := range []string{"+₹302.40 (+1.76%)", "₹17,220.00", "₹17,522.40", "ARBOR · +₹993.60 (+8.00%)", "INDWIND · −₹691.20 (−14.40%)", "76.6%"} {
			if !strings.Contains(reply.Answer, want) {
				t.Fatalf("expected %q in reply %q", want, reply.Answer)
			}
		}
	}
	for question, want := range map[string]string{
		"How is my portfolio doing today?":                 "needs historical portfolio data",
		"How have my holdings performed over 3 months?":    "needs historical portfolio data",
		"How is my portfolio performing against Nifty 50?": "needs dated portfolio transactions and benchmark prices",
	} {
		reply, err := questions.Answer(context.Background(), QuestionInput{Question: question, Example: true}, nil)
		if err != nil || !strings.Contains(reply.Answer, want) || !strings.Contains(reply.Answer, "current equity snapshot") || reply.Research != nil {
			t.Fatalf("expected the period limit in %q: %+v, %v", question, reply, err)
		}
	}
	news, _ := questions.Answer(context.Background(), QuestionInput{Question: "Any news today about my holdings?", Example: true}, nil)
	if news.Research == nil || !strings.Contains(news.Answer, "second packaging line") {
		t.Fatalf("the news question should still use dated evidence: %+v", news)
	}
}

func TestPortfolioPerformanceMarksUnavailableValues(t *testing.T) {
	snapshot := portfolio.ExampleSnapshot()
	zero := portfolio.Decimal("0")
	snapshot.HoldingsComplete = false
	snapshot.Valuation = nil
	snapshot.Holdings[0].AverageCost = &zero
	snapshot.Holdings[1].ReportedPnL = nil
	snapshot.Holdings[1].HoldingsLTP = nil
	snapshot.Quotes = snapshot.Quotes[:1]
	reply := answerPortfolioPerformance(ConnectionView{Snapshot: &snapshot, Stale: true}, "How am I doing?")
	for _, want := range []string{"Total unrealized P/L is unavailable", "₹13,413.60 (partial)", "Stock-level P/L is missing for 1 of 2 holdings", "Holding weights need a complete portfolio"} {
		if !strings.Contains(reply.Answer, want) {
			t.Fatalf("expected %q in reply %q", want, reply.Answer)
		}
	}
	if !reply.Snapshot.Stale || strings.Contains(reply.Answer, "8.00%") || strings.Contains(reply.Answer, "76.6%") {
		t.Fatalf("incomplete, stale or zero-cost data must not yield unsupported percentages: %+v", reply)
	}
	if empty := answerPortfolioPerformance(ConnectionView{Snapshot: &portfolio.Snapshot{HoldingsComplete: true}}, "How am I doing?"); !strings.Contains(empty.Answer, "no equity holdings") {
		t.Fatalf("unexpected empty reply: %+v", empty)
	}
}

func TestVoiceQuestionUsesLocalAnswerWithoutAGroqClient(t *testing.T) {
	// An unavailable model client leaves the checked local fallback usable.
	q := NewQuestions(NewResearch(), &Groq{})
	reply, err := q.Answer(context.Background(), QuestionInput{
		Question: "Could you give me a general overview?", Example: true, Voice: true,
	}, nil)
	if err != nil || !strings.Contains(reply.Answer, "Did you mean") {
		t.Fatalf("expected the local clarification, got %+v, %v", reply, err)
	}
}

func TestSpokenPortfolioPerformanceWorkingWording(t *testing.T) {
	q := NewQuestions(NewResearch(), nil)
	for _, question := range []string{
		"hello so how is mine portfolio working",
		"no soy want to know that to a how's my portfolio working what a profit in have god",
		"tell me how hell's my portfolio performing",
	} {
		reply, err := q.Answer(context.Background(), QuestionInput{Question: question, Example: true, Voice: true}, nil)
		if err != nil || !strings.Contains(reply.Answer, "₹17,522.40") {
			t.Fatalf("expected checked portfolio answer for %q: %+v, %v", question, reply, err)
		}
	}
}

func TestPortfolioPerformanceAcceptsRepeatedHowInVoiceAndText(t *testing.T) {
	q := NewQuestions(NewResearch(), nil)
	for _, voice := range []bool{false, true} {
		for _, question := range []string{
			"tell me how how's my portfolio performing",
			"Could you tell me how how is my portfolio performing?",
			"Tell me how my portfolio is performing",
		} {
			reply, err := q.Answer(context.Background(), QuestionInput{Question: question, Example: true, Voice: voice}, nil)
			if err != nil || reply.Snapshot == nil || !strings.Contains(reply.Answer, "₹17,522.40") {
				t.Fatalf("expected checked performance for %q (voice = %t): %+v, %v", question, voice, reply, err)
			}
		}
	}
	if tool := directQuestion(QuestionInput{Question: "Tell me how to improve my portfolio performance", Voice: true}); tool.Tool == "portfolio_performance" {
		t.Fatal("a request to improve a portfolio should not be treated as a snapshot question")
	}
}
