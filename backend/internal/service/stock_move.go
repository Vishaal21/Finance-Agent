package service

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"portfoliolens/backend/internal/broker"
	"portfoliolens/backend/internal/portfolio"
)

type marketQuoteLookup func(context.Context, string, string) (broker.EquityQuote, error)

const (
	stockMoveHelp    = "Which stock should I check? Try “How much did NSE:INFY move today?” or provide an exchange and symbol."
	stockMoveHistory = "I can compare a trade from today with the broker’s previous close. That period needs historical prices, which are unavailable here."
)

var stockMovePastPeriod = regexp.MustCompile(`(?i)\b(?:yesterday|this (?:week|month|quarter|year)|last (?:trading day|session|week|month|quarter|year)|(?:days?|weeks?|months?|years?) ago|(?:past|last) \d+|since|year to date|year-to-date)\b`)
var stockMoveExplicitDate = regexp.MustCompile(`\b\d{4}-\d{2}-\d{2}\b`)
var stockPerformanceRequest = regexp.MustCompile(`^how (?:(?:is|has|did) )?(.+?)(?:['’]s| is)? (?:performing|perform|performed|doing)(?: (today|yesterday|this week|this month|this year))?$`)

var stockMoveRequests = []*regexp.Regexp{
	regexp.MustCompile(`^(how much did|why did|why is|how did) (.+?) (?:move|rise|fall|drop|gain|do|go up|go down|up|down|rising|falling)(?: (today|yesterday|on \d{4}-\d{2}-\d{2}))?$`),
	regexp.MustCompile(`^(price move for) (.+?)(?: (today|yesterday|on \d{4}-\d{2}-\d{2}))?$`),
}

func directStockMove(question string) questionTool {
	if prefix, split := strings.CutSuffix(question, " to day"); split {
		question = prefix + " today"
	}
	for _, pattern := range stockMoveRequests {
		if match := pattern.FindStringSubmatch(question); match != nil {
			kind := "stock_move"
			if strings.HasPrefix(match[1], "why ") {
				kind = "stock_move_why"
			}
			period, _ := strings.CutPrefix(match[3], "on ")
			return questionTool{Tool: kind, Symbol: strings.TrimSpace(strings.TrimSuffix(match[2], "-")), Date: period}
		}
	}
	if match := stockPerformanceRequest.FindStringSubmatch(question); match != nil {
		return questionTool{Tool: "stock_performance", Symbol: strings.TrimSpace(strings.TrimSuffix(match[1], "-")), Date: match[2]}
	}
	return questionTool{}
}

func canonicalStockName(name string) string {
	market, issuer, valid := researchTarget(name)
	if !valid {
		return name
	}
	for symbol, company := range companyNames {
		if strings.EqualFold(company, strings.TrimSuffix(issuer, " LIMITED")) {
			issuer = symbol
			break
		}
	}
	if market != "" {
		return market + ":" + issuer
	}
	return issuer
}

func spokenStockTarget(name string, snapshot *portfolio.Snapshot) string {
	target := canonicalStockName(name)
	market, symbol, valid := researchTarget(target)
	if !valid {
		return ""
	}
	if market != "" || companyNames[symbol] != "" {
		return target
	}
	var match string
	if snapshot != nil {
		for _, holding := range snapshot.Holdings {
			instrument := holding.Instrument
			if strings.TrimSuffix(strings.ToUpper(instrument.Symbol), "-EQ") == symbol {
				listing := instrument.Exchange + ":" + symbol
				if match != "" && match != listing {
					return ""
				}
				match = listing
			}
		}
	}
	return match
}

func stockClarification(symbol string) QuestionReply {
	reply := QuestionReply{AwaitingStock: true, SuggestedStock: symbol,
		Answer: "I heard a stock performance question. Please say the company name again, or type its trading symbol."}
	if symbol != "" {
		label := symbol
		_, ticker, _ := researchTarget(symbol)
		if company := companyNames[ticker]; company != "" {
			label = company + " (" + ticker + ")"
		}
		reply.Answer = "Did you mean " + label + "? Say yes or give the correct trading symbol."
	}
	return reply
}

func (q Questions) answerStockMove(ctx context.Context, tool questionTool, demo bool, view func() ConnectionView, lookup marketQuoteLookup) QuestionReply {
	exchange, symbol, valid := researchTarget(tool.Symbol)
	if !valid || strings.Contains(symbol, " ") || symbol == "IT" {
		return QuestionReply{Answer: stockMoveHelp}
	}
	if exchange == "" {
		exchange = "NSE"
	}
	now := researchNow(demo)
	if tool.Date != "" && tool.Date != "today" && tool.Date != now.Format(time.DateOnly) {
		return QuestionReply{Answer: stockMoveHistory}
	}

	var result broker.EquityQuote
	var state ConnectionView
	var err error
	if demo {
		snapshot := portfolio.ExampleSnapshot()
		state.Snapshot = &snapshot
		result, err = exampleEquityQuote(snapshot, exchange, symbol)
	} else if lookup == nil {
		err = broker.ErrExpired
	} else {
		quoteCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		result, err = lookup(quoteCtx, exchange, symbol)
		cancel()
		if view != nil {
			state = view()
		}
		// The quote may arrive after the reference time captured before the request.
		now = researchNow(false)
	}
	quotedSymbol := exchange + ":" + symbol
	reply := QuestionReply{StockSymbol: quotedSymbol}
	switch {
	case errors.Is(err, broker.ErrInstrument):
		reply.Answer = "I couldn’t match " + quotedSymbol + " to one equity listing. Check the trading symbol and exchange."
	case errors.Is(err, broker.ErrExpired):
		reply.Answer = "Connect or reconnect Angel One to check " + quotedSymbol + " against the broker’s previous close."
	case err != nil:
		reply.Answer = "A checked Angel One quote for " + quotedSymbol + " is unavailable."
	default:
		move := portfolio.MeasureStockPriceMove(result.Quote, now)
		if move == nil {
			reply.Answer = "I don’t have both the previous close and a dated trade from today for " + quotedSymbol + "."
		} else {
			reply.Answer = describeStockMove(result, *move, demo)
			reply.VoiceResponse = result.Symbol + " traded " + stockMoveDirection(*move) + " versus its previous close."
			if holding := sameStockHolding(state, result); holding != nil {
				if difference := move.CurrentSharesDifference(holding.Quantity); difference != nil {
					reply.Answer += " At the " + string(holding.Quantity) + " shares in your holdings snapshot, the difference in value between those two prices is " + formatRupees(string(*difference)) + "."
					reply.VoiceResponse += " For your current shares, that’s a value difference of " + formatRupees(string(*difference)) + "."
					reply.Snapshot = &QuestionSnapshot{Origin: state.Snapshot.Origin, CapturedAt: state.Snapshot.CapturedAt}
				}
			}
		}
	}
	if demo && err != nil {
		reply.Answer = "The fictional example has prices for ARBOR and INDWIND on NSE. Ask about one of those stocks."
	}
	if tool.Tool == "stock_move_why" {
		reply.Answer += " I can’t establish a cause from the available evidence."
		if reply.VoiceResponse != "" {
			reply.VoiceResponse += " The available evidence can’t establish why."
		}
		if !errors.Is(err, broker.ErrInstrument) {
			// Look up public publications separately from the broker request.
			researchSymbol := quotedSymbol
			if exchange == "NSE" {
				// Company publications are indexed by the underlying symbol, without the EQ series.
				researchSymbol = strings.TrimSuffix(researchSymbol, "-EQ")
			}
			researchCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			news, newsErr := q.research.FindDatedEvidence(researchCtx, researchSymbol, now.Format(time.DateOnly), demo)
			cancel()
			if newsErr == nil {
				reply.Research = &news
				reply.Answer += " " + researchAnswer(news)
			}
		}
	}
	return reply
}

func describeStockMove(result broker.EquityQuote, move portfolio.StockPriceMove, demo bool) string {
	source := "Angel One’s previous reference close"
	if demo {
		source = "the fictional previous close"
	}
	return result.Symbol + " (" + result.Exchange + ") last traded at " + formatRupees(string(move.Price)) +
		" on " + result.Quote.ObservedAt.In(indiaTime).Format("2 Jan 2006 at 15:04:05") + " IST, " + stockMoveDirection(move) +
		" compared with " + source + " of " + formatRupees(string(move.Close)) + "."
}

func stockMoveDirection(move portfolio.StockPriceMove) string {
	if move.Direction == 0 {
		return "unchanged (0.00%)"
	}
	change := "up"
	if move.Direction < 0 {
		change = "down"
	}
	return change + " " + formatRupees(string(move.Amount)) + " (" + string(move.Percentage) + "%)"
}

func sameStockHolding(view ConnectionView, quote broker.EquityQuote) *portfolio.Holding {
	if view.Snapshot == nil || view.Stale {
		return nil
	}
	var match *portfolio.Holding
	for index := range view.Snapshot.Holdings {
		holding := &view.Snapshot.Holdings[index]
		if holding.Instrument.Exchange == quote.Exchange && holding.Instrument.Symbol == quote.Symbol {
			if match != nil {
				return nil
			}
			match = holding
		}
	}
	return match
}

func exampleEquityQuote(snapshot portfolio.Snapshot, exchange, symbol string) (broker.EquityQuote, error) {
	for _, holding := range snapshot.Holdings {
		if exchange != holding.Instrument.Exchange || symbol != holding.Instrument.Symbol {
			continue
		}
		for _, quote := range snapshot.Quotes {
			if quote.InstrumentID == holding.Instrument.ID {
				return broker.EquityQuote{Exchange: exchange, Symbol: symbol, Quote: quote}, nil
			}
		}
	}
	return broker.EquityQuote{}, broker.ErrInstrument
}
