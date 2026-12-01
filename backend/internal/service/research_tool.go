package service

import (
	"context"
	"encoding/xml"
	"errors"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

var (
	ErrResearchInput = errors.New("provide a symbol, BSE scrip code or issuer name and an optional date in YYYY-MM-DD format")
	researchSymbol   = regexp.MustCompile(`^[A-Z0-9][A-Z0-9&_-]{0,19}$`)
	bseScripCode     = regexp.MustCompile(`^\d{6}$`)
	researchIssuer   = regexp.MustCompile(`^[A-Z0-9][A-Z0-9&. _-]{1,69}$`)
	companyNames     = map[string]string{
		"INFY": "Infosys", "TCS": "Tata Consultancy Services", "RELIANCE": "Reliance Industries",
		"VBL":      "Varun Beverages",
		"HDFCBANK": "HDFC Bank", "ICICIBANK": "ICICI Bank", "SBIN": "State Bank of India",
		"AXISBANK": "Axis Bank", "INDUSINDBK": "IndusInd Bank", "KOTAKBANK": "Kotak Mahindra Bank",
	}
	titleWord = regexp.MustCompile(`[A-Za-z0-9&_-]+`)
	htmlTag   = regexp.MustCompile(`<[^>]*>`)
	indiaTime = time.FixedZone("IST", 5*60*60+30*60)
)

type ResearchEvidence struct {
	Source        string     `json:"source"`
	Kind          string     `json:"kind"`
	Title         string     `json:"title"`
	PublishedDate string     `json:"publishedDate"`
	PublishedAt   *time.Time `json:"publishedAt,omitempty"`
	DateEstimated bool       `json:"dateEstimated,omitempty"`
	URL           string     `json:"url,omitempty"`
	excerpt       string
}

type ResearchSourceStatus struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	Status string `json:"status"`
}

type ResearchResult struct {
	Symbol   string                 `json:"symbol"`
	FromDate string                 `json:"fromDate"`
	ToDate   string                 `json:"toDate"`
	Demo     bool                   `json:"demo"`
	Evidence []ResearchEvidence     `json:"evidence"`
	Sources  []ResearchSourceStatus `json:"sources"`
}

type Research struct {
	client    *http.Client
	marketKey string
}

func (r Research) WithMarketNews(key string) Research {
	r.marketKey = strings.TrimSpace(key)
	return r
}

func researchTarget(input string) (market, issuer string, valid bool) {
	issuer = strings.ToUpper(strings.Join(strings.Fields(input), " "))
	if prefix, value, ok := strings.Cut(issuer, ":"); ok {
		if prefix != "NSE" && prefix != "BSE" {
			return "", "", false
		}
		market, issuer = prefix, strings.TrimSpace(value)
	}
	if market == "BSE" && bseScripCode.MatchString(issuer) {
		return market, issuer, true
	}
	valid = strings.ContainsAny(issuer, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") &&
		(researchSymbol.MatchString(issuer) || strings.Contains(issuer, " ") && researchIssuer.MatchString(issuer))
	return market, issuer, valid
}

func NewResearch() Research {
	return Research{client: &http.Client{
		Timeout: 4 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}}
}

// FindDatedEvidence reads public material about a stock by publication date.
func (r Research) FindDatedEvidence(ctx context.Context, symbol, date string, demo bool) (ResearchResult, error) {
	market, symbol, valid := researchTarget(symbol)
	isExampleSymbol := symbol == "ARBOR" || symbol == "INDWIND"
	if !valid || demo != isExampleSymbol {
		return ResearchResult{}, ErrResearchInput
	}

	now := researchNow(demo)
	day, _ := time.ParseInLocation(time.DateOnly, now.Format(time.DateOnly), indiaTime)
	from, to := day.AddDate(0, 0, -6), day
	if date == "today" {
		date = day.Format(time.DateOnly)
	}
	if date != "" {
		requested, err := time.ParseInLocation(time.DateOnly, date, indiaTime)
		if err != nil || requested.After(day) {
			return ResearchResult{}, ErrResearchInput
		}
		from, to = requested, requested
	}

	result := ResearchResult{
		Symbol: symbol, FromDate: from.Format(time.DateOnly), ToDate: to.Format(time.DateOnly),
		Demo: demo, Evidence: []ResearchEvidence{}, Sources: []ResearchSourceStatus{},
	}
	if market != "" {
		result.Symbol = market + ":" + symbol
	}
	end := to.AddDate(0, 0, 1)
	if demo {
		published := now.Add(-2 * time.Hour)
		if !published.Before(from) && published.Before(end) {
			updates := map[string]string{
				"ARBOR":   "ARBOR plans to add a second packaging line at its existing plant.",
				"INDWIND": "INDWIND said it started testing turbines at its new wind farm.",
			}
			result.Evidence = append(result.Evidence, ResearchEvidence{
				Source: "Fictional issuer update", Kind: "issuer", PublishedAt: &published,
				PublishedDate: published.Format(time.DateOnly),
				Title:         symbol + " published an example business update.",
				excerpt:       updates[symbol],
			})
		}
		return result, nil
	}

	type lookup struct {
		status ResearchSourceStatus
		items  []ResearchEvidence
	}
	var workers sync.WaitGroup
	lookups := make([]lookup, len(researchSources)+1)
	for i, source := range researchSources {
		if len(source.symbols) > 0 && !slices.Contains(source.symbols, symbol) {
			continue
		}
		lookups[i].status = ResearchSourceStatus{Name: source.name, URL: source.siteURL, Status: "reference"}
		if source.feedURL == "" || source.kind == "filing" && market == "BSE" {
			continue
		}
		workers.Add(1)
		go func() {
			defer workers.Done()
			lookups[i].items, lookups[i].status.Status = r.feedEvidence(ctx, source, market, symbol, from, end, now)
		}()
	}
	search := &lookups[len(researchSources)]
	search.status = ResearchSourceStatus{Name: "Market news search", URL: "https://tavily.com/", Status: "not_configured"}
	if r.marketKey != "" {
		items, err := r.searchMarketNews(ctx, market, symbol, from, end, now)
		if err == nil {
			search.status.Status = "checked"
			search.items = items
		} else {
			search.status.Status = "unavailable"
		}
	}
	workers.Wait()
	for _, lookup := range lookups {
		if lookup.status.Name != "" {
			result.Sources = append(result.Sources, lookup.status)
			result.Evidence = append(result.Evidence, lookup.items...)
		}
	}

	slices.SortStableFunc(result.Evidence, func(a, b ResearchEvidence) int {
		days := strings.Compare(b.PublishedDate, a.PublishedDate)
		if days == 0 && a.PublishedAt != nil && b.PublishedAt != nil {
			return b.PublishedAt.Compare(*a.PublishedAt)
		}
		if days == 0 && (a.PublishedAt != nil || b.PublishedAt != nil) {
			if a.PublishedAt != nil {
				return -1
			}
			return 1
		}
		return days
	})
	seen := make(map[string]bool)
	unique := result.Evidence[:0]
	for _, item := range result.Evidence {
		if seen[item.URL] {
			continue
		}
		seen[item.URL] = true
		unique = append(unique, item)
		if len(unique) == 10 {
			break
		}
	}
	result.Evidence = unique
	return result, nil
}

func (r Research) feedEvidence(ctx context.Context, source researchSource, market, symbol string, from, end, now time.Time) ([]ResearchEvidence, string) {
	items, err := r.readFeed(ctx, source.feedURL)
	if err != nil {
		return nil, "unavailable"
	}
	var evidence []ResearchEvidence
	triedFilingDetails := false
	for _, item := range items {
		published, hasTime := publicationTime(item.Date)
		if published.IsZero() || published.Before(from) || !published.Before(end) || published.After(now) {
			continue
		}
		title := cleanResearchText(item.Title)
		if title == "" || !matchesFeedIssuer(source.kind, title, symbol) {
			continue
		}
		link := evidenceURL(source.feedURL, item.Link)
		if link == "" {
			continue
		}
		entry := ResearchEvidence{Source: source.name, Kind: source.kind, Title: title,
			PublishedDate: published.Format(time.DateOnly), URL: link,
			excerpt: relevantResearchExcerpt(item.Description, market, symbol)}
		if hasTime {
			entry.PublishedAt = &published
		}
		if source.kind == "filing" {
			description, subject, _ := strings.Cut(cleanResearchText(item.Description), "|SUBJECT:")
			if subject = strings.TrimSpace(subject); subject != "" {
				entry.Title = title + " — " + subject
			}
			entry.excerpt = strings.TrimSpace(description)
			if !triedFilingDetails && isNSEStructuredFiling(link) && strings.Contains(strings.ToLower(subject), "orders passed") {
				triedFilingDetails = true
				if details := r.nseFilingDetails(ctx, entry, title); details != "" {
					entry.excerpt = details
					entry.Title = title + " — penalty disclosed"
				}
			}
		}
		evidence = append(evidence, entry)
	}
	return evidence, "checked"
}

func cleanResearchText(text string) string {
	return strings.Join(strings.Fields(htmlTag.ReplaceAllString(html.UnescapeString(text), " ")), " ")
}

func matchesFeedIssuer(kind, title, symbol string) bool {
	if kind != "filing" {
		return mentionsSymbol(title, symbol)
	}
	if company := companyNames[symbol]; company != "" {
		return filingIssuerName(title) == filingIssuerName(company)
	}
	return mentionsSymbol(title, symbol)
}

func filingIssuerName(value string) string {
	words := titleWord.FindAllString(strings.ToUpper(value), -1)
	return strings.TrimSuffix(strings.TrimSuffix(strings.Join(words, " "), " LIMITED"), " LTD")
}

func researchNow(demo bool) time.Time {
	if demo {
		return time.Date(2026, time.November, 27, 15, 45, 0, 0, indiaTime)
	}
	return time.Now().In(indiaTime)
}

type researchFeedItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	Date        string `xml:"pubDate"`
	Description string `xml:"description"`
}

func (r Research) readFeed(ctx context.Context, feedURL string) ([]researchFeedItem, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, feedURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", researchUserAgent)
	req.Header.Set("Accept", "application/rss+xml, application/xml, text/xml")
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("publisher feed unavailable")
	}
	var feed struct {
		XMLName xml.Name           `xml:"rss"`
		Items   []researchFeedItem `xml:"channel>item"`
	}
	if err := xml.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&feed); err != nil {
		return nil, err
	}
	return feed.Items, nil
}

func mentionsSymbol(title, symbol string) bool {
	// Match whole symbols. Use a verified company-name alias where configured.
	words := titleWord.FindAllString(title, -1)
	for _, word := range words {
		if word == symbol {
			return true
		}
	}
	if company := companyNames[symbol]; company != "" {
		return containsResearchName(words, company)
	}
	return strings.Contains(symbol, " ") && containsResearchName(words, symbol)
}

func containsResearchName(words []string, name string) bool {
	return strings.Contains(" "+strings.ToUpper(strings.Join(words, " "))+" ", " "+strings.ToUpper(strings.Join(titleWord.FindAllString(name, -1), " "))+" ")
}

func evidenceURL(feedURL, link string) string {
	if strings.TrimSpace(link) == "" {
		return ""
	}
	if strings.TrimSpace(link) == "" {
		return ""
	}
	base, _ := url.Parse(feedURL)
	target, err := base.Parse(strings.TrimSpace(link))
	if err != nil || (target.Scheme != "https" && target.Scheme != "http") || target.User != nil || target.Port() != "" {
		return ""
	}
	if strings.TrimPrefix(strings.ToLower(target.Hostname()), "www.") != strings.TrimPrefix(base.Hostname(), "www.") {
		return ""
	}
	target.Scheme = "https"
	return target.String()
}

func publicationTime(value string) (time.Time, bool) {
	value = strings.TrimSpace(value)
	if parsed, err := time.ParseInLocation("02-Jan-2006 15:04:05", value, indiaTime); err == nil {
		return parsed, true
	}
	for _, layout := range []string{time.RFC1123Z, time.RFC1123, time.RFC822Z, time.RFC3339, time.RFC850} {
		parsed, err := time.ParseInLocation(layout, value, indiaTime)
		if err == nil {
			if zone, offset := parsed.Zone(); offset != 0 || zone == "" || zone == "UTC" || zone == "GMT" {
				return parsed.In(indiaTime), true
			}
		}
	}
	// A missing time (SEBI) or timezone (RBI) supports a calendar date only.
	for _, layout := range []string{"2 Jan, 2006 -0700", "Mon, 02 Jan 2006 15:04:05"} {
		date, err := time.ParseInLocation(layout, value, indiaTime)
		if err == nil {
			day := date.In(indiaTime)
			return time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, indiaTime), false
		}
	}
	return time.Time{}, false
}
