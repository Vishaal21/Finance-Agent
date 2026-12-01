package service

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

type researchTransport func(*http.Request) (*http.Response, error)

func (f researchTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestFindDatedEvidence(t *testing.T) {
	hits := make(map[string]int)
	var hitsMutex sync.Mutex
	fake := map[string]string{
		"nsearchives.nseindia.com": " ",
		"www.sebi.gov.in": `<item><title>Order concerning Infosys Limited</title><link>https://www.sebi.gov.in/order</link><pubDate>5 Jan, 2026 +0530</pubDate></item>
		<item><title>Infosys prior update</title><link>https://www.sebi.gov.in/prior</link><pubDate>4 Jan, 2026 +0530</pubDate></item>
		<item><title>Unrelated order</title><link>https://www.sebi.gov.in/other</link><pubDate>5 Jan, 2026 +0530</pubDate></item>
		<item><title>Infosys Results &amp; update</title><link>https://www.sebi.gov.in/results</link><pubDate>Sun, 04 Jan 2026 20:00:00 +0000</pubDate></item>
		<item><title>Infosys Duplicate</title><link>https://www.sebi.gov.in/results</link><pubDate>Sun, 04 Jan 2026 20:00:00 +0000</pubDate></item>
		<item><title>Infosys Unknown date</title><link>https://www.sebi.gov.in/unknown</link></item>
		<item><title>Infosys Another host</title><link>https://other.example/</link><pubDate>5 Jan, 2026 +0530</pubDate></item>`,
	}
	research := Research{client: &http.Client{Transport: researchTransport(func(request *http.Request) (*http.Response, error) {
		host := request.URL.Hostname()
		hitsMutex.Lock()
		hits[host]++
		hitsMutex.Unlock()
		if fake[host] == "" || request.Method != http.MethodGet {
			t.Fatalf("unexpected request to %s", host)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("<rss><channel>" + fake[host] + "</channel></rss>"))}, nil
	})}}
	result, err := research.FindDatedEvidence(context.Background(), "infy", "2026-01-05", false)
	if err != nil || result.Symbol != "INFY" || len(result.Evidence) != 2 {
		t.Fatalf("expected two dated matches: %+v, %v", result, err)
	}
	issuer, regulator := result.Evidence[0], result.Evidence[1]
	if issuer.Title != "Infosys Results & update" || issuer.PublishedAt == nil || issuer.PublishedAt.Hour() != 1 ||
		issuer.PublishedDate != "2026-01-05" || regulator.PublishedAt != nil || regulator.PublishedDate != "2026-01-05" {
		t.Fatal("must filter by India date and preserve date-only evidence")
	}
	if len(hits) != 2 || hits["www.sebi.gov.in"] != 1 || hits["nsearchives.nseindia.com"] != 1 {
		t.Fatal("expected one fetch per configured feed")
	}
}

func TestFindDatedEvidenceMissingSourcesAndExample(t *testing.T) {
	var calls atomic.Int32
	research := Research{client: &http.Client{Transport: researchTransport(func(request *http.Request) (*http.Response, error) {
		calls.Add(1)
		return &http.Response{StatusCode: http.StatusForbidden, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}}
	result, err := research.FindDatedEvidence(context.Background(), "TCS", "2026-01-05", false)
	if err != nil || calls.Load() != 2 || len(result.Evidence) != 0 {
		t.Fatalf("expected two failed feeds and no evidence: %+v, %v", result, err)
	}
	statuses := make(map[string]string)
	for _, source := range result.Sources {
		statuses[source.Name] = source.Status
	}
	if statuses["SEBI"] != "unavailable" || statuses["NSE"] != "unavailable" || statuses["BSE"] != "reference" ||
		statuses["Moneycontrol"] != "reference" {
		t.Fatalf("unexpected sources: %v", statuses)
	}
	result, err = research.FindDatedEvidence(context.Background(), "ARBOR", "", true)
	if err != nil || calls.Load() != 2 || !result.Demo || len(result.Evidence) != 1 || result.Evidence[0].URL != "" {
		t.Fatalf("expected fictional evidence and no fetch: %+v, %v", result, err)
	}
	if _, err := research.FindDatedEvidence(context.Background(), "ARBOR", "", false); err != ErrResearchInput {
		t.Fatal("fictional stock must stay in the example")
	}
	if _, err := research.FindDatedEvidence(context.Background(), "https://example.invalid", "", false); err != ErrResearchInput {
		t.Fatal("expected a ticker, never a request URL")
	}
	if _, err := research.FindDatedEvidence(context.Background(), "2026", "", false); err != ErrResearchInput {
		t.Fatal("numeric tokens in headlines must not match a ticker")
	}
}

func TestNSEFilingMatchesIssuerAndUsesPublicationDate(t *testing.T) {
	const filing = "https://nsearchives.nseindia.com/corporate/xbrl/fixture.xml"
	research := NewResearch()
	research.client.Transport = researchTransport(func(request *http.Request) (*http.Response, error) {
		body := `<rss><channel></channel></rss>`
		switch request.URL.String() {
		case nseAnnouncementsFeed:
			if request.Header.Get("User-Agent") != researchUserAgent {
				t.Error("the exchange feed requires the app user agent")
			}
			body = `<rss><channel>
			<item><title>Reliance Industries Limited</title><link>` + filing + `</link><pubDate>05-Jan-2026 16:41:45</pubDate><description>Reliance Industries Limited informed the Exchange. |SUBJECT: Actions taken or orders passed-XBRL</description></item>
			<item><title>Reliance Mutual Fund Limited</title><link>https://nsearchives.nseindia.com/corporate/other.pdf</link><pubDate>05-Jan-2026 18:00:00</pubDate></item>
			<item><title>Reliance Industries Limited</title><link>https://nsearchives.nseindia.com/corporate/prior.pdf</link><pubDate>04-Jan-2026 16:41:45</pubDate></item>
			</channel></rss>`
		case filing:
			if request.Header.Get("User-Agent") != researchUserAgent {
				t.Error("the exchange filing requires the app user agent")
			}
			body = `<xbrl xmlns:in="urn:in"><in:NameOfTheCompany>Reliance Industries Ltd.</in:NameOfTheCompany>
			<in:DateOfReport>2026-01-05</in:DateOfReport><in:TypeOfActionsTakenOrOrdersPassed>Imposition of fine or penalty</in:TypeOfActionsTakenOrOrdersPassed>
			<in:AmountOfFineOrPenalty>123456</in:AmountOfFineOrPenalty>
			<in:ActionsTakenByListedCompanyWithRespectToTheCommunicationForActionsTakenOrOrdersPassed>The Company intends to file an appeal against the Order.</in:ActionsTakenByListedCompanyWithRespectToTheCommunicationForActionsTakenOrOrdersPassed></xbrl>`
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	result, err := research.FindDatedEvidence(context.Background(), "RELIANCE", "2026-01-05", false)
	if err != nil || len(result.Evidence) != 1 || result.Evidence[0].URL != filing || result.Evidence[0].PublishedAt == nil ||
		result.Evidence[0].PublishedAt.Hour() != 16 || result.Evidence[0].PublishedDate != "2026-01-05" {
		t.Fatalf("expected the original dated NSE filing: %+v, %v", result, err)
	}
	if answer := researchAnswer(result); !strings.Contains(answer, "penalty of ₹1,23,456.00") || !strings.Contains(answer, "intends to appeal") {
		t.Fatalf("expected checked filing details: %s", answer)
	}
}

func TestNewsPreservesToday(t *testing.T) {
	input := QuestionInput{Question: "News for ARBOR today?", Example: true}
	tool := directQuestion(input)
	if tool.Date != "today" || !strings.EqualFold(tool.Symbol, "ARBOR") {
		t.Fatalf("typed date suffix should be separate from the issuer: %+v", tool)
	}
	input.Question = "Okay and tell me what is the news for ARBOR today?"
	tool = directQuestion(input)
	if tool.Tool != "research" || tool.Date != "today" || !strings.EqualFold(tool.Symbol, "ARBOR") {
		t.Fatalf("spoken lead-ins should still reach the exact-day lookup: %+v", tool)
	}
	tool, ok := requestedQuestionTool(modelToolCall("news", "get_market_news", `{"symbol":"ARBOR"}`), input)
	if !ok || tool.Date != "2026-11-27" {
		t.Fatalf("an omitted provider date must preserve today: %+v, %v", tool, ok)
	}
}
