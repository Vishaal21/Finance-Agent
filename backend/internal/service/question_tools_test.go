package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"portfoliolens/backend/internal/portfolio"
	"strings"
	"testing"
)

func modelToolCall(id, name, args string) groqToolCall {
	call := groqToolCall{ID: id, Type: "function"}
	call.Function.Name, call.Function.Arguments = name, args
	return call
}

func modelReply(t *testing.T, message groqMessage) *http.Response {
	t.Helper()
	data, err := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": message}}})
	if err != nil {
		t.Fatal(err)
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(data)))}
}

func TestGroqToolLoopUsesOneModelAndCheckedOutputs(t *testing.T) {
	calls := 0
	model := NewGroq("test-key")
	model.client.Transport = researchTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		var request struct {
			Model    string
			Tools    []groqTool
			Messages []groqMessage
		}
		if err := json.NewDecoder(req.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		if request.Model != portfolioToolModel || len(request.Tools) != len(portfolioTools) || req.Header.Get("Authorization") != "Bearer test-key" {
			t.Fatal("expected a single configured model with all enabled tools")
		}
		last := request.Messages[len(request.Messages)-1]
		switch calls {
		case 1:
			if last.Role != "user" || !strings.Contains(last.Content, "Can you tell how ARBOR performed today") ||
				strings.Contains(last.Content, "₹") || strings.Contains(last.Content, "Example") {
				t.Fatal("expected only the question and limited context before tool execution")
			}
			return modelReply(t, groqMessage{ToolCalls: []groqToolCall{
				modelToolCall("quote", "get_quotes", `{"symbol":"ARBOR","date":"today"}`),
			}}), nil
		case 2:
			if last.Role != "tool" || last.ToolCallID != "quote" || !strings.Contains(last.Content, "15:30:00 IST") ||
				!strings.Contains(last.Content, "₹86.40") {
				t.Fatalf("expected checked quote, got %+v", last)
			}
			return modelReply(t, groqMessage{ToolCalls: []groqToolCall{
				modelToolCall("exposure", "get_exposure", `{"group_by":"stock"}`),
			}}), nil
		case 3:
			if last.Role != "tool" || last.ToolCallID != "exposure" || !strings.Contains(last.Content, "76.55%") {
				t.Fatalf("expected the existing exposure calculation, got %+v", last)
			}
			return modelReply(t, groqMessage{Content: `{"voice_response":[1],"display_response":[2,1]}`}), nil
		default:
			t.Fatal("unexpected extra provider call")
			return nil, nil
		}
	})
	q := NewQuestions(NewResearch(), model)
	reply, err := q.Answer(context.Background(), QuestionInput{
		Question: "Can you tell how ARBOR performed today and show my stock exposure?", Voice: true, Example: true,
	}, nil)
	if err != nil || calls != 3 || reply.StockSymbol != "NSE:ARBOR" || !strings.Contains(reply.Answer, "76.55%") ||
		!strings.Contains(reply.Answer, "15:30:00 IST") || !strings.Contains(reply.VoiceResponse, "₹86.40") ||
		strings.Contains(reply.VoiceResponse, "15:30:00") || strings.Contains(reply.VoiceResponse, "76.55%") {
		t.Fatalf("expected checked display and short speech from one loop: %+v, %v", reply, err)
	}
}

func TestToolArgumentsAndFinalSelectionAreChecked(t *testing.T) {
	for _, call := range []groqToolCall{
		modelToolCall("one", "get_quotes", `{"symbol":"INDWIND","date":"today"}`),
		modelToolCall("two", "get_quotes", `{"symbol":"ARBOR","date":"2026-12-01"}`),
		modelToolCall("three", "get_quotes", `{"symbol":"ARBOR","owner":"another-user"}`),
		modelToolCall("four", "trade", `{"symbol":"ARBOR"}`),
	} {
		if _, ok := requestedQuestionTool(call, QuestionInput{Question: "How did ARBOR move today?"}); ok {
			t.Fatalf("accepted unchecked tool arguments: %+v", call)
		}
	}
	reply, ok := compileToolAnswer([]checkedToolResult{{ID: 1, Display: "ARBOR fell ₹4.80.", Voice: "ARBOR fell ₹4.80."}},
		`{"voice_response":"ARBOR rose ₹99,000","display_response":[99]}`)
	if !ok || reply.Answer != "ARBOR fell ₹4.80." || reply.VoiceResponse != reply.Answer {
		t.Fatalf("unvalidated model output should fall back to the checked result: %+v", reply)
	}
}

func TestModelQuoteRetainsHistoricalPeriod(t *testing.T) {
	q := NewQuestions(NewResearch(), nil)
	tool, ok := requestedQuestionTool(modelToolCall("price", "get_quotes", `{"symbol":"ARBOR"}`),
		QuestionInput{Question: "How did ARBOR do this week?"})
	if !ok {
		t.Fatal("expected a checked ticker")
	}
	reply, err := q.executeQuestionTool(context.Background(), QuestionInput{Question: "How did ARBOR do this week?", Example: true}, tool, nil, nil)
	if err != nil || reply.Answer != stockMoveHistory || reply.StockSymbol != "" {
		t.Fatalf("a historical question must never use today's quote: %+v, %v", reply, err)
	}
}

func TestSectorInvestmentQuestionUsesCoverageAndCost(t *testing.T) {
	view := func() ConnectionView {
		snapshot := portfolio.ExampleSnapshot()
		snapshot.Holdings[0].Sector = "Fast-moving consumer goods"
		snapshot.Holdings[1].Sector = ""
		return ConnectionView{Snapshot: &snapshot}
	}
	input := QuestionInput{Question: "Okay and how much I have invested in FMCG?"}
	tool, ok := requestedQuestionTool(modelToolCall("exposure", "get_exposure", `{"group_by":"sector"}`), input)
	if !ok || tool.sectorName != "FMCG" || !tool.sectorInvested {
		t.Fatalf("the named sector and cost basis were lost: %+v", tool)
	}
	q := NewQuestions(NewResearch(), nil)
	reply, err := q.Answer(context.Background(), input, view)
	if err != nil || !strings.Contains(reply.Answer, "₹12,420.00") || !strings.Contains(reply.Answer, "partial") ||
		strings.Contains(reply.Answer, "₹13,413.60") {
		t.Fatalf("expected partial invested cost rather than current value: %+v, %v", reply, err)
	}
	current := QuestionInput{Question: "What is the current value of my holdings in the FMCG sector?"}
	reply, err = q.Answer(context.Background(), current, view)
	if err != nil || !strings.Contains(reply.Answer, "₹13,413.60") || !strings.Contains(reply.Answer, "partial") {
		t.Fatalf("expected partial current value: %+v, %v", reply, err)
	}
	reply, err = q.Answer(context.Background(), input, func() ConnectionView {
		snapshot := portfolio.ExampleSnapshot()
		for i := range snapshot.Holdings {
			snapshot.Holdings[i].Sector = ""
		}
		return ConnectionView{Snapshot: &snapshot}
	})
	if err != nil || !strings.Contains(reply.Answer, "can’t calculate your FMCG invested cost") || strings.Contains(reply.Answer, "₹") {
		t.Fatalf("unknown labels must not produce a total: %+v, %v", reply, err)
	}
}
