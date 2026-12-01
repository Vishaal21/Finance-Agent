package service

import (
	"context"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"portfoliolens/backend/internal/broker"
	"portfoliolens/backend/internal/repository"
)

type Questions struct {
	research Research
	groq     *Groq
}

func NewQuestions(research Research, groq *Groq) Questions {
	return Questions{research: research, groq: groq}
}

type QuestionInput struct {
	Question         string                 `json:"question"`
	PreviousSymbol   string                 `json:"previousSymbol,omitempty"`
	Example          bool                   `json:"example,omitempty"`
	AwaitingHorizon  bool                   `json:"awaitingHorizon,omitempty"`
	Voice            bool                   `json:"voice,omitempty"`
	VoiceCandidate   string                 `json:"voiceCandidate,omitempty"`
	AwaitingStock    bool                   `json:"awaitingStock,omitempty"`
	SuggestedStock   string                 `json:"suggestedStock,omitempty"`
	NewsConfirmation *StockNewsConfirmation `json:"newsConfirmation,omitempty"`
}

type QuestionReply struct {
	Answer           string                 `json:"answer,omitempty"`
	VoiceResponse    string                 `json:"voice_response,omitempty"`
	Snapshot         *QuestionSnapshot      `json:"snapshot,omitempty"`
	Research         *ResearchResult        `json:"research,omitempty"`
	Sources          []FinanceSource        `json:"sources,omitempty"`
	StockSymbol      string                 `json:"stockSymbol,omitempty"`
	AwaitingHorizon  bool                   `json:"awaitingHorizon,omitempty"`
	AwaitingStock    bool                   `json:"awaitingStock,omitempty"`
	SuggestedStock   string                 `json:"suggestedStock,omitempty"`
	NewsConfirmation *StockNewsConfirmation `json:"newsConfirmation,omitempty"`
}

type QuestionSnapshot struct {
	Origin     string    `json:"origin"`
	CapturedAt time.Time `json:"capturedAt"`
	Stale      bool      `json:"stale"`
}

type questionTool struct {
	Tool   string
	Symbol string
	Date   string
	Topic  string

	sectorGrouping bool
	sectorName     string
	sectorInvested bool
}

var (
	newsRequest   = regexp.MustCompile(`(?i)^(news (?:for|about)|summari[sz]e news (?:for|about)) (.+?)(?: (?:on (\d{4}-\d{2}-\d{2})|(today)))?$`)
	spokenNews    = regexp.MustCompile(`\b(?:what(?: is|['’]s) (?:the )?news|any (?:news|story|stories|updates?)) (?:for|about|on) `)
	followUpNews  = regexp.MustCompile(`(?i)^(?:any )?news (?:on|for|about) (?:it|that stock)$`)
	tradeQuestion = regexp.MustCompile(`\b(?:should i (?:buy|sell)|what (?:stock|stocks) should i (?:buy|sell)|recommend (?:a |some )?(?:stock|stocks))\b`)
	spokenLeadIn  = regexp.MustCompile(`^(?:(?:i want to know|(?:can you |could you )?tell(?: me)?|please|so basically|basically|so|um+|uh+)[,.:!?]*\s+)+`)
	repeatedHow   = regexp.MustCompile(`^(?:how )+(how(?:['’]s| (?:is|are|has|have))\b)`)
	spokenHow     = regexp.MustCompile(`\bhow\b`)
)

func cleanQuestion(question string) (string, error) {
	question = strings.TrimSpace(question)
	if question == "" || strings.ContainsRune(question, 0) || utf8.RuneCountInString(question) > 500 {
		return "", repository.ErrInvalid
	}
	return question, nil
}

func (q Questions) Answer(ctx context.Context, input QuestionInput, view func() ConnectionView) (QuestionReply, error) {
	return q.answer(ctx, input, view, nil)
}

func (q Questions) AnswerForConnection(ctx context.Context, input QuestionInput, connection *Connection, owner string) (QuestionReply, error) {
	return q.answer(ctx, input, func() ConnectionView { return connection.View(owner) }, func(ctx context.Context, exchange, symbol string) (broker.EquityQuote, error) {
		return connection.equityQuote(ctx, owner, exchange, symbol)
	})
}

func (q Questions) answer(ctx context.Context, input QuestionInput, view func() ConnectionView, quote marketQuoteLookup) (reply QuestionReply, err error) {
	defer func() {
		if err == nil {
			if reply.VoiceResponse == "" {
				reply.VoiceResponse = reply.Answer
			}
			reply.VoiceResponse = shortVoiceResponse(reply.VoiceResponse)
		}
	}()
	question, err := cleanQuestion(input.Question)
	if err != nil {
		return QuestionReply{}, err
	}
	input.Question = question
	input.PreviousSymbol = strings.ToUpper(strings.TrimSpace(input.PreviousSymbol))
	if _, _, valid := researchTarget(input.PreviousSymbol); !valid {
		input.PreviousSymbol = ""
	}
	if input.NewsConfirmation != nil {
		if reply, handled := q.confirmStockNews(ctx, input, view); handled {
			return reply, ctx.Err()
		}
	}
	if q.groq != nil && q.groq.client != nil {
		if result, ok := q.answerWithTools(ctx, input, view, quote); ok {
			return result, ctx.Err()
		}
	}
	tool := directQuestion(input)
	if tool.Tool == "stock_performance" && tool.Date != "" && tool.Date != "today" {
		return QuestionReply{Answer: stockMoveHistory}, nil
	}
	if tool.Tool == "stock_performance" || tool.Tool == "" && (input.AwaitingStock || input.Voice && input.VoiceCandidate != "") {
		snapshot := questionPortfolio(input.Example, view).Snapshot
		if tool.Tool == "stock_performance" && !input.Voice {
			tool.Tool, tool.Symbol = "stock_move", canonicalStockName(tool.Symbol)
		} else {
			name := tool.Symbol
			if strings.EqualFold(name, "it") {
				name = input.PreviousSymbol
			}
			if tool.Tool == "" && input.AwaitingStock {
				name = strings.TrimRight(input.Question, "?.! ")
				switch strings.ToLower(name) {
				case "yes", "yeah", "yep", "correct", "that's right":
					name = input.SuggestedStock
				}
			}
			if symbol := spokenStockTarget(name, snapshot); symbol != "" {
				tool.Tool, tool.Symbol = "stock_move", symbol
			} else {
				return stockClarification(spokenStockTarget(input.VoiceCandidate, snapshot)), nil
			}
		}
	}

	if tool.Tool == "" && input.AwaitingHorizon {
		tool.Tool = directHorizon(input.Question)
	}
	return q.executeQuestionTool(ctx, input, tool, view, quote)
}

func (q Questions) executeQuestionTool(ctx context.Context, input QuestionInput, tool questionTool, view func() ConnectionView, quote marketQuoteLookup) (QuestionReply, error) {
	if err := ctx.Err(); err != nil {
		return QuestionReply{}, err
	}

	switch tool.Tool {
	case "confirm_news_stock":
		return proposeStockNews(input, tool, view), nil
	case "invested_cost", "current_value", "example_holdings", "investment_review", "portfolio_brief", "portfolio_performance", "get_exposure", "stock_impact":
		portfolioView := questionPortfolio(input.Example, view)
		if tool.sectorName != "" {
			return answerSectorValue(portfolioView, tool.sectorName, tool.sectorInvested), nil
		}
		if tool.Tool == "stock_impact" {
			return answerStockImpact(portfolioView, tool.Symbol), nil
		}
		if tool.Tool == "get_exposure" {
			return answerExposure(portfolioView, tool.sectorGrouping), nil
		}
		if tool.Tool == "portfolio_brief" {
			return q.answerPortfolioBrief(ctx, portfolioView, tool.Date), ctx.Err()
		}
		if tool.Tool == "portfolio_performance" {
			return answerPortfolioPerformance(portfolioView, input.Question), nil
		}
		return answerFromSnapshot(tool.Tool, portfolioView), nil
	case "snapshot_time":
		return QuestionReply{Answer: "It shows when the holdings and quotes were fetched. Each quote also has its own exchange last-trade time."}, nil
	case "research", "research_summary":
		return q.answerResearch(ctx, tool, input.Example), ctx.Err()
	case "stock_move", "stock_move_why":
		// Keep the user's time window even if the model omitted it from the tool request.
		explicitDate := stockMoveExplicitDate.FindString(input.Question)
		if stockMovePastPeriod.MatchString(input.Question) || explicitDate != "" && explicitDate != researchNow(input.Example).Format(time.DateOnly) {
			return QuestionReply{Answer: stockMoveHistory}, nil
		}
		if strings.EqualFold(tool.Symbol, "it") {
			tool.Symbol = input.PreviousSymbol
		}
		return q.answerStockMove(ctx, tool, input.Example, view, quote), ctx.Err()
	case "greeting":
		return QuestionReply{Answer: "Hey! What’s on your mind about your money or investments?"}, nil
	case "finance_education":
		return answerEducation(tool.Topic), ctx.Err()
	case "trade_question":
		return QuestionReply{Answer: "I can help you review the facts behind the decision. Ask “News for” followed by the company name or ticker to check recent updates."}, nil
	case "horizon_near", "horizon_long", "horizon_unsure":
		return answerHorizon(tool.Tool), nil
	default:
		if input.AwaitingHorizon {
			return QuestionReply{Answer: investmentHorizonQuestion, AwaitingHorizon: true}, nil
		}
		if input.Voice && strings.HasPrefix(strings.ToLower(input.Question), "i want to know how ") {
			return QuestionReply{Answer: "Which stock or portfolio figure should I check? Try saying the company name, or “How is my portfolio performing?”"}, nil
		}
		return QuestionReply{Answer: "Did you mean how much you invested, what your portfolio is worth, or recent news for a stock? For news, include the ticker."}, nil
	}
}

func directQuestion(input QuestionInput) questionTool {
	normalized := strings.ToLower(strings.Join(strings.Fields(strings.TrimRight(input.Question, "?.! ")), " "))
	normalized = spokenLeadIn.ReplaceAllString(normalized, "")
	normalized = repeatedHow.ReplaceAllString(normalized, "$1")
	if tool := stockImpactFollowup(input); tool.Tool != "" {
		return tool
	}
	switch normalized {
	case "how much have i invested", "how much did i invest", "total invested", "show my invested cost":
		return questionTool{Tool: "invested_cost"}
	case "what's my portfolio worth", "what is my portfolio worth", "what is my current portfolio value", "current value":
		return questionTool{Tool: "current_value"}
	case "which stocks are in this example":
		if input.Example {
			return questionTool{Tool: "example_holdings"}
		}
	case "what does the snapshot time mean":
		return questionTool{Tool: "snapshot_time"}
	case "show my sector exposure", "show my sector allocation", "what is my sector exposure", "what's my biggest sector", "what is my biggest sector", "what is my largest sector", "what's my largest sector", "which sector am i most exposed to":
		return questionTool{Tool: "get_exposure", sectorGrouping: true}
	case "show my stock exposure", "show my stock allocation", "what is my stock exposure", "what is my biggest holding", "what's my biggest holding", "what is my largest holding", "what's my largest holding":
		return questionTool{Tool: "get_exposure"}
	case "hi", "hello", "hey", "hi bro", "hello bro", "hey bro", "hi there", "hey there":
		return questionTool{Tool: "greeting"}
	}
	newsQuestion := normalized
	if leadIn := spokenNews.FindStringIndex(normalized); leadIn != nil {
		newsQuestion = "news for " + normalized[leadIn[1]:]
	}
	if match := newsRequest.FindStringSubmatch(newsQuestion); match != nil {
		tool := "research"
		if strings.HasPrefix(match[1], "summari") {
			tool = "research_summary"
		}
		symbol := match[2]
		if symbol == "it" || symbol == "that stock" {
			symbol = input.PreviousSymbol
		}
		if _, _, valid := researchTarget(symbol); valid && !portfolioBriefSubject.MatchString(symbol) {
			date := match[3]
			if match[4] != "" {
				date = "today"
			}
			return questionTool{Tool: tool, Symbol: symbol, Date: date}
		}
	}
	if input.PreviousSymbol != "" && followUpNews.MatchString(normalized) {
		return questionTool{Tool: "research", Symbol: input.PreviousSymbol}
	}
	if sector := namedSectorRequest(normalized); sector.sectorName != "" {
		return sector
	}
	if portfolioPerformanceRequest.MatchString(normalized) {
		return questionTool{Tool: "portfolio_performance"}
	}
	if input.Voice {
		if start := spokenHow.FindStringIndex(normalized); start != nil {
			question := normalized[start[0]:]
			if portfolioPerformanceRequest.MatchString(question) || spokenPortfolioPerformanceRequest.MatchString(question) {
				return questionTool{Tool: "portfolio_performance"}
			}
		}
	}

	if move := directStockMove(normalized); move.Tool != "" {
		return move
	}
	if date, matches := portfolioBriefDate(normalized); matches {
		return questionTool{Tool: "portfolio_brief", Date: date}
	}
	if topic := directEducation(normalized); topic != "" {
		return questionTool{Tool: "finance_education", Topic: topic}
	}
	if tradeQuestion.MatchString(normalized) {
		return questionTool{Tool: "trade_question"}
	}
	if investmentReviewRequest.MatchString(normalized) {
		return questionTool{Tool: "investment_review"}
	}
	return questionTool{}
}

func (q Questions) answerResearch(ctx context.Context, tool questionTool, demo bool) QuestionReply {
	result, err := q.research.FindDatedEvidence(ctx, tool.Symbol, tool.Date, demo)
	if err != nil {
		if demo {
			return QuestionReply{Answer: "For fictional news, try ARBOR or INDWIND and use a date within the example period."}
		}
		return QuestionReply{Answer: "Which ticker and date should I check? Try “News for INFY” or include a date in YYYY-MM-DD format."}
	}
	return QuestionReply{Answer: researchAnswer(result), Research: &result, StockSymbol: canonicalStockName(result.Symbol)}
}

func answerFromSnapshot(tool string, view ConnectionView) QuestionReply {
	if tool == "investment_review" {
		return answerInvestmentReview(view)
	}
	snapshot := view.Snapshot
	if snapshot == nil || snapshot.Valuation == nil {
		return QuestionReply{Answer: "Connect Angel One or refresh Holdings to get a portfolio snapshot."}
	}
	reply := QuestionReply{Snapshot: &QuestionSnapshot{
		Origin: snapshot.Origin, CapturedAt: snapshot.CapturedAt, Stale: view.Stale,
	}}
	if tool == "example_holdings" {
		var holdings []string
		for _, holding := range snapshot.Holdings {
			holdings = append(holdings, holding.Instrument.Symbol+": "+string(holding.Quantity)+" shares.")
		}
		reply.Answer = strings.Join(holdings, " ")
		return reply
	}
	label, total := "Total invested", snapshot.Valuation.InvestedCost
	if tool == "current_value" {
		label, total = "Current portfolio value", snapshot.Valuation.CurrentValue
	}
	if total.Amount == nil {
		reply.Answer = label + " is unavailable for this snapshot."
		return reply
	}
	reply.Answer = label + ": " + formatRupees(string(*total.Amount)) + "."
	if total.Partial {
		reply.Answer += " This is a partial total. Some holdings are missing the data needed to include them."
	}
	return reply
}

func formatRupees(amount string) string {
	whole, paise, _ := strings.Cut(amount, ".")
	if len(whole) > 3 {
		prefix, last := whole[:len(whole)-3], whole[len(whole)-3:]
		for len(prefix) > 2 {
			last = prefix[len(prefix)-2:] + "," + last
			prefix = prefix[:len(prefix)-2]
		}
		whole = prefix + "," + last
	}
	return "₹" + whole + "." + paise
}
