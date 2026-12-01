package service

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"portfoliolens/backend/internal/portfolio"
)

var (
	namedSectorCost    = regexp.MustCompile(`\b(?:invest|invested|invested cost|investment) (?:in|into) ([a-z -]{2,40})$`)
	namedSectorCurrent = regexp.MustCompile(`\bcurrent value\b.*\b(?:in|for|of) ([a-z -]{2,40})$`)
)

func namedSectorRequest(question string) questionTool {
	normalized := strings.ToLower(strings.TrimRight(question, "?.! "))
	match := namedSectorCost.FindStringSubmatch(normalized)
	invested := match != nil
	if !invested {
		match = namedSectorCurrent.FindStringSubmatch(normalized)
	}
	if match == nil {
		return questionTool{}
	}
	name := portfolio.SectorName(strings.TrimPrefix(strings.TrimSuffix(match[1], " sector"), "the "))
	switch strings.ToLower(name) {
	case "fmcg", "banking", "energy", "consumer goods", "financial services", "healthcare", "information technology":
		name = strings.ToUpper(name[:1]) + name[1:]
		return questionTool{Tool: "get_exposure", sectorGrouping: true, sectorName: name, sectorInvested: invested}
	default:
		return questionTool{}
	}
}

func answerExposure(view ConnectionView, bySector bool) QuestionReply {
	snapshot := view.Snapshot
	if snapshot == nil {
		return QuestionReply{Answer: "Connect Angel One or refresh Holdings to check your exposure."}
	}
	reply := QuestionReply{Snapshot: &QuestionSnapshot{
		Origin: snapshot.Origin, CapturedAt: snapshot.CapturedAt, Stale: view.Stale,
	}}
	exposure := portfolio.CalculateExposure(*snapshot, bySector)
	if exposure.Total.Amount == nil {
		reply.Answer = "Exposure is unavailable because there are no usable prices in this snapshot."
		return reply
	}
	if exposure.HoldingCount == 0 {
		reply.Answer = "This snapshot has no equity holdings."
		return reply
	}

	grouping := "stock"
	if bySector {
		grouping = "sector"
	}
	var summary, spoken string
	switch {
	case len(exposure.Largest) == 0:
		summary = "The priced holdings have zero value, so percentage weights are unavailable."
	case bySector && len(exposure.Allocation) == 1 && exposure.Allocation[0].Label == portfolio.UnknownSector:
		summary = "Your holdings snapshot has no sector labels, so I can’t calculate a sector breakdown."
	case bySector && slices.Contains(exposure.Largest, portfolio.UnknownSector):
		summary = "Too much of your portfolio is missing sector labels to identify the largest sector."
	case len(exposure.Largest) > 1:
		summary = fmt.Sprintf("%s tie for the largest priced %s exposure.", strings.Join(exposure.Largest, ", "), grouping)
	default:
		top := exposure.Allocation[0]
		summary = fmt.Sprintf("%s is the largest group by priced value at %s (%s%% of priced equity).", top.Label, formatRupees(string(*top.Value)), *top.Weight)
		spoken = fmt.Sprintf("%s is the largest group at %s rupees. That is %s percent of priced equity.", top.Label, strings.TrimSuffix(string(*top.Value), ".00"), *top.Weight)
	}
	if spoken == "" {
		spoken = summary
	}
	coverage := fmt.Sprintf("Prices cover %d of %d holdings. Priced equity total is %s.", exposure.PricedHoldings, exposure.HoldingCount, formatRupees(string(*exposure.Total.Amount)))
	if exposure.Total.Partial {
		coverage += " Coverage is partial. Weights use the priced holdings only."
		spoken += " Coverage is partial."
	}
	if bySector {
		for _, group := range exposure.Allocation {
			if group.Label == portfolio.UnknownSector {
				coverage += " Some holdings have unknown sector labels."
				if !strings.Contains(summary, "sector labels") {
					spoken += " Some holdings have unknown sector labels."
				}
				break
			}
		}
	}

	lines := []string{"Exposure by " + grouping}
	for _, group := range exposure.Allocation {
		line := group.Label
		if bySector {
			line += " · " + strings.Join(group.Stocks, ", ")
		}
		if group.Value == nil {
			line += " · Price unavailable"
		} else {
			line += " · " + formatRupees(string(*group.Value))
			if group.Weight != nil {
				line += " · " + string(*group.Weight) + "%"
			}
			if group.Partial {
				line += " · Some prices unavailable"
			}
		}
		lines = append(lines, line)
	}
	if exposure.OldestTrade != nil {
		coverage += " Oldest included trade was " + exposure.OldestTrade.In(indiaTime).Format("02 Jan 2006 at 15:04 MST") + "."
	}
	if exposure.UndatedPrices > 0 {
		coverage += fmt.Sprintf(" Prices without a trade time: %d.", exposure.UndatedPrices)
	}
	if snapshot.Origin == "demo" {
		coverage = "Fictional example. " + coverage
		spoken = "In this fictional example, " + spoken
	} else {
		coverage = "Live holdings snapshot. " + coverage
	}
	if !snapshot.CapturedAt.IsZero() {
		coverage += " Snapshot captured " + snapshot.CapturedAt.In(indiaTime).Format("02 Jan 2006 at 15:04 MST") + "."
	}
	reply.Answer = strings.Join([]string{summary, strings.Join(lines, "\n"), coverage}, "\n\n")
	reply.VoiceResponse = spoken
	return reply
}

func answerSectorValue(view ConnectionView, sector string, invested bool) QuestionReply {
	if view.Snapshot == nil {
		return QuestionReply{Answer: "Connect Angel One or refresh Holdings so I can check " + sector + "."}
	}
	snapshot := view.Snapshot
	reply := QuestionReply{Snapshot: &QuestionSnapshot{Origin: snapshot.Origin, CapturedAt: snapshot.CapturedAt, Stale: view.Stale}}
	result := portfolio.CalculateSectorValue(*snapshot, sector, invested)
	metric := "current value"
	if invested {
		metric = "invested cost"
	}
	if result.Amount == nil {
		reply.Answer = "I can’t calculate your " + sector + " " + metric + " from this snapshot. I’m missing sector labels or values needed for that total."
		return reply
	}
	amount := formatRupees(string(*result.Amount))
	if result.Partial {
		reply.VoiceResponse = "The " + sector + " " + metric + " I can verify is " + amount + ". This is a partial total."
		reply.Answer = reply.VoiceResponse + " Some holdings, sector labels, or values are missing."
		return reply
	}
	reply.Answer = "Your " + sector + " " + metric + " is " + amount + "."
	return reply
}
