package service

import (
	"regexp"
	"strings"

	"portfoliolens/backend/internal/portfolio"
)

var (
	eventImpact       = regexp.MustCompile(`(?i)\b(?:this|that|it|the news|the filing|the announcement)\b.*\b(?:affect|impact|effect|change|mean)\b|\b(?:impact|effect)\b.*\b(?:this|that|it|the news|the filing|the announcement)\b`)
	personalPortfolio = regexp.MustCompile(`(?i)\bmy (?:portfolio|holdings|investments)\b`)
)

func stockImpactFollowup(input QuestionInput) questionTool {
	if !personalPortfolio.MatchString(input.Question) || !eventImpact.MatchString(input.Question) {
		return questionTool{}
	}
	return questionTool{Tool: "stock_impact", Symbol: canonicalStockName(input.PreviousSymbol)}
}

func answerStockImpact(view ConnectionView, target string) QuestionReply {
	exchange, symbol, valid := researchTarget(target)
	if !valid || strings.Contains(symbol, " ") {
		return QuestionReply{Answer: "Which company’s news do you mean? Give me its name or ticker and I can check your exposure."}
	}
	label := companyNames[symbol]
	if label == "" {
		label = symbol
	}
	reply := QuestionReply{StockSymbol: target}
	if view.Snapshot == nil {
		reply.Answer = "Connect Angel One or refresh Holdings so I can check how much of your portfolio is exposed to " + label + "."
		return reply
	}
	snapshot := view.Snapshot
	reply.Snapshot = &QuestionSnapshot{Origin: snapshot.Origin, CapturedAt: snapshot.CapturedAt, Stale: view.Stale}
	const priceLimit = "I can’t tell from that information whether the stock will rise or fall."
	var matched *portfolio.Holding
	for i := range snapshot.Holdings {
		holding := &snapshot.Holdings[i]
		listing := holding.Instrument
		if (exchange != "" && !strings.EqualFold(listing.Exchange, exchange)) ||
			strings.TrimSuffix(strings.ToUpper(listing.Symbol), "-EQ") != strings.TrimSuffix(symbol, "-EQ") {
			continue
		}
		if matched != nil {
			reply.Answer = "I found more than one " + label + " holding. Which exchange or listing should I check?"
			return reply
		}
		matched = holding
	}
	if matched == nil {
		if snapshot.HoldingsComplete {
			reply.Answer = "I don’t see a direct " + label + " holding in this equity snapshot. " + priceLimit
		} else {
			reply.Answer = "This holdings snapshot is incomplete, so I can’t verify whether you hold " + label + ". " + priceLimit
		}
		return reply
	}

	groupLabel := matched.Instrument.Symbol
	if matched.Instrument.Exchange != "" {
		reply.StockSymbol = matched.Instrument.Exchange + ":" + strings.TrimSuffix(matched.Instrument.Symbol, "-EQ")
		groupLabel += " (" + matched.Instrument.Exchange + ")"
	}
	exposure := portfolio.CalculateExposure(*snapshot, false)
	for _, group := range exposure.Allocation {
		if group.Label != groupLabel {
			continue
		}
		if group.Value == nil {
			reply.Answer = "You hold " + label + ", but a usable price is missing. I can’t calculate your exposure. " + priceLimit
			return reply
		}
		reply.VoiceResponse = label + " is worth " + formatRupees(string(*group.Value)) + " in your holdings snapshot."
		if group.Weight != nil && !exposure.Total.Partial {
			reply.VoiceResponse += " That’s " + string(*group.Weight) + "% of your current equity value."
		} else {
			reply.VoiceResponse += " I can’t verify its share of the whole portfolio."
		}
		reply.VoiceResponse += " " + priceLimit
		reply.Answer = reply.VoiceResponse + "\n\nThis is your exposure in the current snapshot. A company-level amount in a filing doesn’t directly change the value of your shares by that amount."
		return reply
	}
	reply.Answer = "I found " + label + " in your holdings but couldn’t verify its exposure. " + priceLimit
	return reply
}
