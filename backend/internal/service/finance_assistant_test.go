package service

import (
	"context"
	"strings"
	"testing"

	"portfoliolens/backend/internal/portfolio"
)

func TestFinanceAssistantWithoutModel(t *testing.T) {
	ctx := context.Background()
	questions := NewQuestions(NewResearch(), nil)
	answer := func(text string) QuestionReply {
		t.Helper()
		reply, err := questions.Answer(ctx, QuestionInput{Question: text, Example: true}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return reply
	}
	if reply := answer("hi bro"); !strings.HasPrefix(reply.Answer, "Hey!") {
		t.Fatalf("casual greetings should get a greeting: %+v", reply)
	}
	if reply := answer("Which stocks should I buy?"); !strings.Contains(reply.Answer, "review the facts behind the decision") {
		t.Fatalf("a trade question should offer a factual review: %+v", reply)
	}
	if reply := answer("how should i make too much profit and be very rich bro."); !reply.AwaitingHorizon || !strings.Contains(reply.Answer, "76.6%") {
		t.Fatalf("the wealth question should reach the portfolio review: %+v", reply)
	}
	if reply := answer("What does diversification mean?"); len(reply.Sources) != 1 ||
		reply.Sources[0].URL != sebiRiskURL || !strings.Contains(reply.Answer, "spreading exposure") {
		t.Fatalf("education should include the reviewed source without a model: %+v", reply)
	}
	if reply := answer("What is the current inflation rate?"); len(reply.Sources) != 0 {
		t.Fatalf("a current rate should not be answered as an evergreen lesson: %+v", reply)
	}
	if reply := answer("Any news today about my holdings?"); reply.Snapshot == nil || !strings.Contains(reply.Answer, "76.6%") ||
		!strings.Contains(reply.Answer, "second packaging line") ||
		reply.Research == nil || !reply.Research.Demo || reply.Research.Symbol != "ARBOR" || len(reply.Research.Evidence) != 1 ||
		reply.Research.FromDate != reply.Research.ToDate {
		t.Fatalf("briefing should combine the snapshot and dated evidence: %+v", reply)
	}
	snapshot := portfolio.ExampleSnapshot()
	snapshot.HoldingsComplete = false
	reply, err := questions.Answer(ctx, QuestionInput{Question: "Any news about my holdings?"}, func() ConnectionView {
		return ConnectionView{Snapshot: &snapshot, Stale: true}
	})
	if err != nil || reply.Research != nil || reply.Snapshot == nil || !reply.Snapshot.Stale || !strings.Contains(reply.Answer, "Which ticker") {
		t.Fatalf("partial data should clarify the ticker: %+v, %v", reply, err)
	}
}
