package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"html"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

const marketSearchURL = "https://api.tavily.com/search"

// Use one publisher policy for every exchange and issuer. Results link to the publisher.
var marketPublishers = map[string]string{
	"reuters.com":                  "Reuters",
	"business-standard.com":        "Business Standard",
	"economictimes.indiatimes.com": "The Economic Times",
	"livemint.com":                 "Mint",
	"thehindubusinessline.com":     "BusinessLine",
	"financialexpress.com":         "Financial Express",
	"moneycontrol.com":             "Moneycontrol",
}

func (r Research) searchMarketNews(ctx context.Context, exchange, symbol string, from, end, now time.Time) ([]ResearchEvidence, error) {
	query := symbol + " Indian listed company"
	if exchange == "" {
		query += " NSE BSE"
	} else {
		query += " " + exchange
	}
	if name := companyNames[symbol]; name != "" {
		query += " " + name
	}
	domains := make([]string, 0, len(marketPublishers))
	for domain := range marketPublishers {
		domains = append(domains, domain)
	}
	slices.Sort(domains)
	params := map[string]any{
		"query": query, "topic": "news", "search_depth": "basic", "max_results": 8,
		"start_date":             from.AddDate(0, 0, -1).Format(time.DateOnly),
		"include_published_date": true, "filter_by_published_date": true, "include_domains": domains, "include_answer": false,
		"include_raw_content": false, "auto_parameters": false,
	}
	if !end.After(now) {
		params["end_date"] = end.Format(time.DateOnly)
	}
	body, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, marketSearchURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+r.marketKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("market news search unavailable")
	}
	var payload struct {
		Results []struct {
			Title, URL, Content string
			Date                string `json:"published_date"`
		} `json:"results"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 256<<10)).Decode(&payload); err != nil {
		return nil, err
	}
	if payload.Results == nil {
		return nil, errors.New("market news response omitted its results")
	}
	items := make([]ResearchEvidence, 0, len(payload.Results))
	for _, result := range payload.Results {
		link, err := url.Parse(result.URL)
		if err != nil || link.Scheme != "https" || link.User != nil || link.Port() != "" || link.Path == "" {
			continue
		}
		publisher := marketPublisher(link.Hostname())
		if publisher == "" {
			continue
		}
		when, _ := publicationTime(result.Date)
		if when.IsZero() {
			when, _ = time.ParseInLocation(time.DateOnly, result.Date, indiaTime)
		}
		if when.IsZero() || when.Before(from) || !when.Before(end) || when.After(now) {
			continue
		}
		title := strings.Join(strings.Fields(htmlTag.ReplaceAllString(html.UnescapeString(result.Title), " ")), " ")
		headlineMatches := mentionsSymbol(title, symbol)
		// An exchange-qualified identifier can confirm a headline that spells out the issuer.
		exchangeMatches := marketIdentifierInExcerpt(result.Content, exchange, symbol)
		if title == "" || !headlineMatches && !exchangeMatches {
			continue
		}
		link.Fragment, link.RawFragment = "", ""
		items = append(items, ResearchEvidence{
			Source: publisher, Kind: "news", Title: title, URL: link.String(),
			PublishedDate: when.Format(time.DateOnly), DateEstimated: true,
			excerpt: relevantResearchExcerpt(result.Content, exchange, symbol),
		})
	}
	return items, nil
}

func marketIdentifierInExcerpt(content, exchange, symbol string) bool {
	if !researchSymbol.MatchString(symbol) {
		return false
	}
	words := titleWord.FindAllString(content, -1)
	for _, market := range []string{"NSE", "BSE"} {
		if exchange != "" && exchange != market {
			continue
		}
		if containsResearchName(words, market+" "+symbol) || containsResearchName(words, market+" symbol "+symbol) ||
			(market == "BSE" && bseScripCode.MatchString(symbol) && containsResearchName(words, market+" scrip code "+symbol)) {
			return true
		}
	}
	return false
}

func marketPublisher(host string) string {
	host = strings.ToLower(host)
	for domain, name := range marketPublishers {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return name
		}
	}
	return ""
}
