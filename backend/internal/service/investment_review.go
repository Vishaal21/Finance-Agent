package service

import (
	"regexp"
	"strconv"
	"strings"

	"portfoliolens/backend/internal/portfolio"
)

const investmentHorizonQuestion = "Might you need this money within a year, or can it stay invested longer?"

var (
	investmentReviewRequest = regexp.MustCompile(
		`\b(?:(?:make|earn) +(?:(?:more|too much|a lot of) +)?profits?|(?:make|earn|get) +better +returns?|` +
			`(?:build +wealth|become +(?:very +)?rich|get +rich)|` +
			`(?:increase|improve|grow|boost|maximi[sz]e)(?: +[a-z]+){0,4} +(?:profits?|returns?|portfolio|investments?)|` +
			`(?:manage|review) +(?:my|the) +(?:portfolio|investments?))\b`,
	)
	horizonDuration = regexp.MustCompile(
		`^(?:i (?:might need it|may need it|need it|can wait) )?(?:for |in |within |about )?` +
			`(\d{1,3}|one|two|three|four|five|six|seven|eight|nine|ten|eleven|twelve) (month|year)s?$`,
	)
)

func answerInvestmentReview(view ConnectionView) QuestionReply {
	reply := QuestionReply{AwaitingHorizon: true}
	snapshot := view.Snapshot
	if snapshot == nil {
		reply.Answer = "We can start by checking how much of your equity value depends on one stock. Connect Angel One or refresh Holdings so I can check that. " + investmentHorizonQuestion
		return reply
	}
	reply.Snapshot = &QuestionSnapshot{Origin: snapshot.Origin, CapturedAt: snapshot.CapturedAt, Stale: view.Stale}

	switch largest := portfolio.LargestStockConcentration(*snapshot); {
	case largest != nil:
		weight := string(largest.Percent) + "% of your equity value (" + formatRupees(string(largest.Value)) + ")"
		if len(largest.Symbols) == 1 {
			reply.Answer = "Let’s start with how much depends on one stock. " + largest.Symbols[0] + " is your largest holding at " + weight + "."
		} else {
			last := len(largest.Symbols) - 1
			names := strings.Join(largest.Symbols[:last], ", ") + " and " + largest.Symbols[last]
			reply.Answer = "Your largest holdings are tied. " + names + " each account for " + weight + "."
		}
	case snapshot.HoldingsComplete && len(snapshot.Holdings) == 0:
		reply.Answer = "This snapshot shows no equity holdings."
	case snapshot.HoldingsComplete && snapshot.Valuation != nil && snapshot.Valuation.CurrentValue.Amount != nil && !snapshot.Valuation.CurrentValue.Partial:
		reply.Answer = "The equity value in this snapshot is zero, so there’s no share of the total to calculate."
	default:
		reply.Answer = "The snapshot is missing some holdings or prices. Refresh Holdings so I can check how much of the total depends on one stock."
	}
	reply.Answer += " " + investmentHorizonQuestion
	return reply
}

func directHorizon(question string) string {
	text := strings.ToLower(strings.TrimRight(question, "?.! "))
	switch text {
	case "within a year", "within the year", "in a year", "a year", "one year or less", "soon", "short term":
		return "horizon_near"
	case "later", "more than a year", "longer than a year", "several years", "longer", "long term":
		return "horizon_long"
	case "not sure", "i'm not sure", "i’m not sure", "i don't know", "undecided":
		return "horizon_unsure"
	}
	match := horizonDuration.FindStringSubmatch(text)
	if match == nil {
		return ""
	}
	length, err := strconv.Atoi(match[1])
	if err != nil {
		for index, word := range []string{"one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten", "eleven", "twelve"} {
			if match[1] == word {
				length = index + 1
				break
			}
		}
	}
	if match[2] == "year" {
		length *= 12
	}
	if length > 12 {
		return "horizon_long"
	}
	return "horizon_near"
}

func answerHorizon(tool string) QuestionReply {
	switch tool {
	case "horizon_near":
		return QuestionReply{Answer: "If you’ll need the money within a year, start with the amount and the date. Estimate how much of that amount would need to come from these shares. A drop close to your deadline would leave less time to wait it out."}
	case "horizon_long":
		return QuestionReply{Answer: "If the money can stay invested longer, review how much of your portfolio depends on a single company and how large a temporary drop you could tolerate. Compare those with what you’re investing for."}
	default:
		return QuestionReply{Answer: "Start with what you’re investing for and the earliest date you might need the money. That will help you decide how much a drop in these holdings could disrupt your goal."}
	}
}
