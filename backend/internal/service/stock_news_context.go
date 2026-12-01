package service

import (
	"context"
	"regexp"
	"strings"
	"time"

	"portfoliolens/backend/internal/portfolio"
)

var stockNewsIntent = regexp.MustCompile(`(?i)\b(?:news|stories|story|updates?|filings?|announcements?|headlines?)\b`)

type StockNewsConfirmation struct {
	Symbol string `json:"symbol"`
	Date   string `json:"date,omitempty"`
}

type heldStock struct {
	Symbol   string `json:"symbol"`
	Exchange string `json:"exchange"`
	Name     string `json:"name,omitempty"`
}

func questionPortfolio(example bool, view func() ConnectionView) ConnectionView {
	if example {
		snapshot := portfolio.ExampleSnapshot()
		return ConnectionView{Snapshot: &snapshot}
	}
	if view != nil {
		return view()
	}
	return ConnectionView{}
}

func heldStocks(snapshot *portfolio.Snapshot) []heldStock {
	if snapshot == nil {
		return nil
	}
	var stocks []heldStock
	seen := make(map[string]bool)
	for _, holding := range snapshot.Holdings {
		listing := holding.Instrument
		exchange := strings.ToUpper(strings.TrimSpace(listing.Exchange))
		symbol := strings.ToUpper(strings.TrimSpace(listing.Symbol))
		if exchange == "NSE" {
			symbol = strings.TrimSuffix(symbol, "-EQ")
		}
		key := exchange + ":" + symbol
		if exchange == "" || seen[key] {
			continue
		}
		if _, _, valid := researchTarget(key); !valid || !researchSymbol.MatchString(symbol) {
			continue
		}
		seen[key] = true
		stocks = append(stocks, heldStock{Symbol: symbol, Exchange: exchange, Name: companyNames[symbol]})
	}
	return stocks
}

func matchHeldStock(snapshot *portfolio.Snapshot, requested string) (heldStock, bool) {
	exchange, symbol, valid := researchTarget(canonicalStockName(requested))
	if !valid {
		return heldStock{}, false
	}
	if exchange != "BSE" {
		symbol = strings.TrimSuffix(symbol, "-EQ")
	}
	var match heldStock
	for _, stock := range heldStocks(snapshot) {
		if stock.Symbol != symbol || exchange != "" && stock.Exchange != exchange {
			continue
		}
		if match.Symbol != "" {
			return heldStock{}, false
		}
		match = stock
	}
	return match, match.Symbol != ""
}

func proposeStockNews(input QuestionInput, tool questionTool, view func() ConnectionView) QuestionReply {
	stock, ok := matchHeldStock(questionPortfolio(input.Example, view).Snapshot, tool.Symbol)
	if !ok {
		return QuestionReply{Answer: "Which company’s news should I check? Please say its company name or ticker."}
	}
	name := stock.Name
	if name == "" {
		name = stock.Symbol
	}
	label := name + " on " + stock.Exchange
	if name != stock.Symbol {
		label = name + ", " + stock.Symbol + " on " + stock.Exchange
	}
	return QuestionReply{
		Answer:           "Did you mean " + label + "? Say yes and I’ll check the news.",
		NewsConfirmation: &StockNewsConfirmation{Symbol: stock.Exchange + ":" + stock.Symbol, Date: tool.Date},
	}
}

func (q Questions) confirmStockNews(ctx context.Context, input QuestionInput, view func() ConnectionView) (QuestionReply, bool) {
	switch strings.ToLower(strings.TrimRight(input.Question, "?.! ")) {
	case "no", "nope", "that's not it", "that’s not it":
		return QuestionReply{Answer: "Which company’s news should I check? Please say its company name or ticker."}, true
	case "yes", "yes please", "yes, please", "yeah", "yep", "correct", "that's right", "that’s right":
	default:
		return QuestionReply{}, false
	}
	pending := input.NewsConfirmation
	stock, ok := matchHeldStock(questionPortfolio(input.Example, view).Snapshot, pending.Symbol)
	if !ok {
		return QuestionReply{Answer: "I can’t verify that match in your current holdings. Please say the company name or ticker."}, true
	}
	if pending.Date != "" {
		if _, err := time.Parse(time.DateOnly, pending.Date); err != nil {
			return QuestionReply{Answer: "Which date should I check for the news?"}, true
		}
	}
	return q.answerResearch(ctx, questionTool{Tool: "research", Symbol: stock.Exchange + ":" + stock.Symbol, Date: pending.Date}, input.Example), true
}
