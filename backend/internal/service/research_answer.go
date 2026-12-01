package service

import (
	"html"
	"regexp"
	"strings"
	"time"
)

var (
	researchSentence = regexp.MustCompile(`[^.!?](?:[^.!?]|[.!?][^[:space:]])*[.!?](?:[[:space:]]|$)`)
	researchAdvice   = regexp.MustCompile(`(?i)^(?:buy|sell|accumulate|reduce|overweight|underweight|hold)\s|\b(?:price target|target price|buy now|sell now|stocks? to buy|stocks? to sell|buy recommendation|sell recommendation|should (?:you |i )?(?:buy|sell)|recommend(?:s|ed)? (?:buying|selling))\b`)
)

func relevantResearchExcerpt(content, exchange, symbol string) string {
	clean := strings.Join(strings.Fields(htmlTag.ReplaceAllString(html.UnescapeString(content), " ")), " ")
	for _, match := range researchSentence.FindAllString(clean, -1) {
		sentence := strings.TrimSpace(match)
		words := len(strings.Fields(sentence))
		if words < 5 || words > 25 || len(sentence) > 300 || researchAdvice.MatchString(sentence) {
			continue
		}
		if mentionsSymbol(sentence, symbol) || marketIdentifierInExcerpt(sentence, exchange, symbol) {
			return sentence
		}
	}
	return ""
}

type researchUpdate struct {
	Source        string
	Date          string
	Text          string
	DateEstimated bool
	Filing        bool
}

func researchAnswer(result ResearchResult) string {
	if len(result.Evidence) == 0 {
		return noResearchAnswer(result)
	}
	details, headlines := []researchUpdate{}, []researchUpdate{}
	for _, item := range result.Evidence {
		if item.excerpt != "" {
			details = append(details, researchUpdate{item.Source, item.PublishedDate, item.excerpt, item.DateEstimated, item.Kind == "filing"})
		} else if item.Title != "" && !researchAdvice.MatchString(item.Title) {
			headlines = append(headlines, researchUpdate{item.Source, item.PublishedDate, item.Title, item.DateEstimated, item.Kind == "filing"})
		}
	}
	updates := details
	if len(updates) == 0 {
		updates = headlines
	}
	if len(updates) == 0 {
		return "I found links for " + result.Symbol + ", but couldn’t find a factual update to summarize from them."
	}
	selected := updates[0]
	if result.Demo {
		return "Here’s the fictional update. " + selected.Text
	}
	date, _ := time.Parse(time.DateOnly, selected.Date)
	if selected.Filing {
		return "In an NSE filing dated " + date.Format("2 January 2006") + ", " + selected.Text
	}
	dateLabel := " on "
	if selected.DateEstimated {
		dateLabel = " around "
	}
	return selected.Source + " reported" + dateLabel + date.Format("2 January 2006") + ", “" + selected.Text + "”"
}

func noResearchAnswer(result ResearchResult) string {
	if result.Demo {
		return "There’s no fictional update for " + result.Symbol + " in that date range."
	}
	checked, limited := false, false
	for _, source := range result.Sources {
		checked = checked || source.Status == "checked"
		limited = limited || source.Status == "unavailable" || source.Status == "not_configured"
	}
	if !checked {
		return "I couldn’t check recent publications for " + result.Symbol + ". The sources below link to public listings and news."
	}
	message := "I couldn’t find a dated update for " + result.Symbol + " in the sources I checked for that period."
	if day, err := time.Parse(time.DateOnly, result.FromDate); err == nil && result.FromDate == result.ToDate {
		message = "I couldn’t verify an update for " + result.Symbol + " dated " + day.Format("2 January 2006") + " in the sources I checked."
	}
	if limited {
		message += " Some sources were unavailable."
	}
	return message
}
