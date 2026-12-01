package service

import (
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strings"

	"portfoliolens/backend/internal/portfolio"
)

var (
	portfolioPerformanceRequest       = regexp.MustCompile(`^(?:(?:(?:how (?:is|are|has|have)|how['’]s) ` + portfolioSubject + `|how ` + portfolioSubject + ` (?:is|are|has|have)) (?:doing|performing|performed|done|working)|(?:show|summarize|review) (?:me )?my portfolio performance|(?:my )?portfolio (?:performance|returns?)|am i (?:up or down|in profit or loss)(?: overall)?)\b`)
	spokenPortfolioPerformanceRequest = regexp.MustCompile(`^how (?:\p{L}+['’]s )?` + portfolioSubject + ` (?:doing|performing|working)\b`)
	portfolioDayOrRange               = regexp.MustCompile(`(?i)\b(?:today|yesterday|this (?:week|month|quarter|year)|last (?:trading day|session|week|month|quarter|year)|year to date|year-to-date|(?:past|last|over|for) (?:\d+|[a-z]+) (?:days|weeks|months|years)|since (?:last|\d|january|february|march|april|may|june|july|august|september|october|november|december))\b`)
	portfolioBenchmark                = regexp.MustCompile(`(?i)\b(?:nifty|sensex|benchmark|(?:beat(?:ing)?|outperform(?:ed|ing)?) the market|(?:against|compared to|vs\.?) (?:the )?market)\b`)
)

const portfolioSubject = `(?:my|mine|the) (?:portfolio|porfolio|holdings|stocks|investments)`

func answerPortfolioPerformance(view ConnectionView, question string) QuestionReply {
	snapshot := view.Snapshot
	if snapshot == nil {
		return QuestionReply{Answer: "Connect Angel One or refresh Holdings so I can review your equity performance."}
	}
	reply := QuestionReply{Snapshot: &QuestionSnapshot{Origin: snapshot.Origin, CapturedAt: snapshot.CapturedAt, Stale: view.Stale}}
	if snapshot.HoldingsComplete && len(snapshot.Holdings) == 0 {
		reply.Answer = "This snapshot has no equity holdings to review."
		return reply
	}

	valuation := snapshot.Valuation
	if valuation == nil {
		computed := portfolio.CalculateValuation(*snapshot)
		valuation = &computed
	}
	sections := []string{}
	switch {
	case portfolioBenchmark.MatchString(question):
		sections = append(sections, "A benchmark comparison needs dated portfolio transactions and benchmark prices. Here’s the current equity snapshot.")
	case portfolioDayOrRange.MatchString(question) || isoResearchDate.MatchString(question):
		sections = append(sections, "A return for that period needs historical portfolio data. Here’s the current equity snapshot.")
	}
	spoken := strings.Join(sections, " ")
	if amount := reportedNumber(snapshot.ReportedTotalPnL); snapshot.HoldingsComplete && amount != nil {
		basis := "Broker-reported unrealized P/L"
		if snapshot.Origin == "demo" {
			basis = "Unrealized P/L in the fictional example"
		}
		sections = append(sections, basis+" is "+formatPerformancePnL(amount, snapshot.ReportedTotalPnLPercent)+" on current equity holdings.")
		spoken += " " + spokenPortfolioPnL(amount, snapshot.ReportedTotalPnLPercent, snapshot.Origin == "demo")
	} else {
		const unavailable = "Total unrealized P/L is unavailable for these equity holdings."
		sections = append(sections, unavailable)
		spoken += " " + unavailable
	}
	reply.VoiceResponse = strings.TrimSpace(spoken) + " The current value is " + performanceTotal(valuation.CurrentValue) + "."
	sections = append(sections, "Invested "+performanceTotal(valuation.InvestedCost)+" · Current value "+performanceTotal(valuation.CurrentValue))
	if positions := performancePositions(*snapshot); positions != "" {
		sections = append(sections, positions)
	}
	if largest := portfolio.LargestStockConcentration(*snapshot); largest != nil {
		if len(largest.Symbols) == 1 {
			sections = append(sections, largest.Symbols[0]+" is your largest holding at "+string(largest.Percent)+"% of current equity value. The same percentage move in this stock affects your equity total more than it would in any smaller holding.")
		} else {
			sections = append(sections, strings.Join(largest.Symbols, ", ")+" are tied for the largest holding, each at "+string(largest.Percent)+"% of current equity value.")
		}
	} else {
		sections = append(sections, "Holding weights need a complete portfolio with a positive equity value.")
	}
	reply.Answer = strings.Join(sections, "\n\n")
	return reply
}

func spokenPortfolioPnL(amount *big.Rat, reportedPercent *portfolio.Decimal, demo bool) string {
	prefix := "Your broker reports "
	if demo {
		prefix = "The fictional portfolio shows "
	}
	sign, value := performanceSign(amount)
	description := "no unrealized gain or loss"
	if sign == "+" {
		description = "an unrealized gain of " + formatRupees(value)
	} else if sign == "−" {
		description = "an unrealized loss of " + formatRupees(value)
	}
	if percent := reportedNumber(reportedPercent); percent != nil {
		percentSign, percentValue := performanceSign(percent)
		if sign == percentSign && sign != "" {
			description += ", or " + percentValue + "%"
		} else if sign != percentSign {
			description += ", with a reported change from cost of " + percentSign + percentValue + "%"
		}
	}
	return prefix + description + "."
}

func performanceTotal(total portfolio.ValueTotal) string {
	if total.Amount == nil {
		return "unavailable"
	}
	value := formatRupees(string(*total.Amount))
	if total.Partial {
		value += " (partial)"
	}
	return value
}

func performancePositions(snapshot portfolio.Snapshot) string {
	type result struct {
		text      string
		magnitude *big.Rat
	}
	positions := []result{}
	for _, holding := range snapshot.Holdings {
		if amount := reportedNumber(holding.ReportedPnL); amount != nil {
			percent := holding.ReportedPnLPercent
			if average := reportedNumber(holding.AverageCost); average == nil || average.Sign() == 0 {
				percent = nil
			}
			positions = append(positions, result{
				text:      holding.Instrument.Symbol + " · " + formatPerformancePnL(amount, percent),
				magnitude: new(big.Rat).Abs(amount),
			})
		}
	}
	if len(positions) == 0 {
		return "Stock-level unrealized P/L is unavailable."
	}
	slices.SortStableFunc(positions, func(a, b result) int { return b.magnitude.Cmp(a.magnitude) })
	const maxShown = 3
	lines := []string{"Unrealized P/L by stock"}
	for _, position := range positions[:min(maxShown, len(positions))] {
		lines = append(lines, position.text)
	}
	if len(positions) > maxShown {
		lines = append(lines, "Showing the three largest rupee moves relative to cost.")
	}
	if missing := len(snapshot.Holdings) - len(positions); missing > 0 {
		lines = append(lines, fmt.Sprintf("Stock-level P/L is missing for %d of %d holdings.", missing, len(snapshot.Holdings)))
	}
	return strings.Join(lines, "\n")
}

func reportedNumber(decimal *portfolio.Decimal) *big.Rat {
	if decimal == nil {
		return nil
	}
	value, _ := new(big.Rat).SetString(string(*decimal))
	return value
}

func formatPerformancePnL(amount *big.Rat, decimalPercent *portfolio.Decimal) string {
	sign, value := performanceSign(amount)
	text := sign + formatRupees(value)
	if percent := reportedNumber(decimalPercent); percent != nil {
		sign, value = performanceSign(percent)
		text += " (" + sign + value + "%)"
	}
	return text
}

func performanceSign(number *big.Rat) (sign, absolute string) {
	absolute = new(big.Rat).Abs(number).FloatString(2)
	if absolute != "0.00" {
		sign = "+"
		if number.Sign() < 0 {
			sign = "−"
		}
	}
	return sign, absolute
}
