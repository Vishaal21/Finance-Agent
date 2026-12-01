package service

import (
	"context"
	"regexp"
	"strings"
	"time"

	"portfoliolens/backend/internal/portfolio"
)

var (
	portfolioBriefSubject = regexp.MustCompile(`\b(?:my (?:stock holdings|holdings|stocks|portfolio|investments)|this portfolio)\b`)
	portfolioNewsRequest  = regexp.MustCompile(`\b(?:news|updates?|headlines|watch)\b.*\b(?:my (?:stock holdings|holdings|stocks|portfolio|investments)|this portfolio)\b`)
	isoResearchDate       = regexp.MustCompile(`\b\d{4}-\d{2}-\d{2}\b`)
)

func portfolioBriefDate(normalized string) (string, bool) {
	if !portfolioNewsRequest.MatchString(normalized) {
		return "", false
	}
	if date := isoResearchDate.FindString(normalized); date != "" {
		return date, true
	}
	if strings.Contains(" "+normalized+" ", " today ") {
		return "today", true
	}
	return "", true
}

func (q Questions) answerPortfolioBrief(ctx context.Context, view ConnectionView, date string) QuestionReply {
	snapshot := view.Snapshot
	if snapshot == nil {
		return QuestionReply{Answer: "Connect Angel One or refresh Holdings so I can look up news relevant to your holdings. For a specific stock, tell me its ticker."}
	}
	reply := QuestionReply{Snapshot: &QuestionSnapshot{Origin: snapshot.Origin, CapturedAt: snapshot.CapturedAt, Stale: view.Stale}}
	largest := portfolio.LargestStockConcentration(*snapshot)
	if largest == nil {
		reply.Answer = "I need a complete snapshot with priced holdings to identify your largest exposure. Which ticker would you like me to check for news?"
		return reply
	}
	if len(largest.Symbols) > 1 {
		reply.Answer = "Your largest positions are tied. Which one would you like to check: " + strings.Join(largest.Symbols, ", ") + "?"
		return reply
	}
	holding := largest.Symbols[0]
	symbol := strings.TrimSuffix(holding, "-EQ")
	demo := snapshot.Origin == "demo"
	if !demo {
		for _, row := range snapshot.Holdings {
			if row.Instrument.Symbol == holding {
				symbol = row.Instrument.Exchange + ":" + symbol
				break
			}
		}
	}
	reply.Answer = "I checked " + holding + ", your largest holding at " + string(largest.Percent) + "% of your equity value."
	if date == "today" {
		date = researchNow(demo).Format(time.DateOnly)
	}
	result, err := q.research.FindDatedEvidence(ctx, symbol, date, demo)
	if err != nil {
		reply.Answer += " Which ticker or publication date should I check? Use YYYY-MM-DD for an exact date."
		return reply
	}
	reply.Research = &result
	reply.Answer = researchAnswer(result) + " " + reply.Answer
	return reply
}
