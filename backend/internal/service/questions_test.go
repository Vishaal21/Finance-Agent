package service

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"portfoliolens/backend/internal/portfolio"
)

func TestQuestionsReadCheckedSnapshot(t *testing.T) {
	snapshot := portfolio.ExampleSnapshot()
	calculated := portfolio.CalculateValuation(snapshot)
	if !reflect.DeepEqual(calculated, *snapshot.Valuation) {
		t.Fatal("the published example totals must match Go valuation")
	}
	questions := NewQuestions(NewResearch(), nil)
	ctx := context.Background()
	for _, test := range []struct {
		question, answer string
	}{
		{"How much have I invested?", "Total invested: ₹17,220.00."},
		{"What's my portfolio worth?", "Current portfolio value: ₹17,522.40."},
	} {
		reply, err := questions.Answer(ctx, QuestionInput{Question: test.question, Example: true}, nil)
		if err != nil || reply.Answer != test.answer || reply.Snapshot == nil || reply.Snapshot.Origin != "demo" {
			t.Fatalf("checked demo reply for %q: %+v, %v", test.question, reply, err)
		}
	}
	snapshot.Origin = "live"
	partialAmount := portfolio.Decimal("1234567.89")
	snapshot.Valuation.InvestedCost = portfolio.ValueTotal{Amount: &partialAmount, Partial: true}
	snapshot.Valuation.CurrentValue = portfolio.ValueTotal{}
	view := func() ConnectionView { return ConnectionView{Snapshot: &snapshot, Stale: true} }
	reply, err := questions.Answer(ctx, QuestionInput{Question: "How much have I invested?"}, view)
	if err != nil || !strings.Contains(reply.Answer, "₹12,34,567.89. This is a partial total.") || !reply.Snapshot.Stale ||
		!reply.Snapshot.CapturedAt.Equal(snapshot.CapturedAt) {
		t.Fatalf("partial and stale totals should be labeled: %+v, %v", reply, err)
	}
	reply, err = questions.Answer(ctx, QuestionInput{Question: "What's my portfolio worth?"}, view)
	if err != nil || !strings.Contains(reply.Answer, "unavailable") {
		t.Fatalf("missing value should remain unknown: %+v, %v", reply, err)
	}
	reply, err = questions.Answer(ctx, QuestionInput{Question: "Any news on it?", PreviousSymbol: "ARBOR", Example: true}, nil)
	if err != nil || reply.Research == nil || reply.Research.Symbol != "ARBOR" || !reply.Research.Demo {
		t.Fatalf("follow-up should use the previous public symbol: %+v, %v", reply, err)
	}
}

func TestInvestmentReviewQuestionAndFollowUp(t *testing.T) {
	questions := NewQuestions(NewResearch(), nil)
	ctx := context.Background()
	const original = "i want to make more profit what should i do?"
	review, err := questions.Answer(ctx, QuestionInput{Example: true, Question: original}, nil)
	if err != nil || !strings.Contains(review.Answer, "ARBOR is your largest holding at 76.6% of your equity value (₹13,413.60)") ||
		!strings.HasSuffix(review.Answer, investmentHorizonQuestion) || !review.AwaitingHorizon || review.Snapshot == nil || review.Snapshot.Origin != "demo" {
		t.Fatalf("the prompt from the screenshot should return a checked review and one follow-up: %+v, %v", review, err)
	}
	for _, test := range []struct {
		text string
		want string
	}{
		{"I might need it in six months", "within a year"},
		{"5 years", "invested longer"},
		{"Not sure", "earliest date"},
		{"What's my portfolio worth?", "₹17,522.40"},
	} {
		input := QuestionInput{Example: true, AwaitingHorizon: review.AwaitingHorizon, Question: test.text}
		reply, err := questions.Answer(ctx, input, nil)
		if err != nil || !strings.Contains(reply.Answer, test.want) || reply.AwaitingHorizon {
			t.Fatalf("unexpected follow-up for %q: %+v, %v", test.text, reply, err)
		}
	}
	unclear, _ := questions.Answer(ctx, QuestionInput{Example: true, AwaitingHorizon: true, Question: "yes"}, nil)
	if !unclear.AwaitingHorizon || unclear.Answer != investmentHorizonQuestion {
		t.Fatalf("an ambiguous answer should keep the same question open: %+v", unclear)
	}
	newConversation, _ := questions.Answer(ctx, QuestionInput{Example: true, Question: "six months"}, nil)
	if newConversation.AwaitingHorizon || strings.Contains(newConversation.Answer, "If you’ll need") {
		t.Fatalf("a new conversation must not inherit the timing question: %+v", newConversation)
	}
	snapshot := portfolio.ExampleSnapshot()
	snapshot.Origin = "live"
	snapshot.HoldingsComplete = false
	unavailable, err := questions.Answer(ctx, QuestionInput{Question: "How can I grow my investments?"}, func() ConnectionView {
		return ConnectionView{Snapshot: &snapshot, Stale: true}
	})
	if err != nil || !strings.Contains(unavailable.Answer, "missing some holdings or prices") || strings.Contains(unavailable.Answer, "%") ||
		!unavailable.AwaitingHorizon || unavailable.Snapshot == nil || !unavailable.Snapshot.Stale {
		t.Fatalf("an incomplete snapshot must ask about timing without guessing weight: %+v, %v", unavailable, err)
	}
}
