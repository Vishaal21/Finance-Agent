package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestSharedMarketNewsSearch(t *testing.T) {
	ctx := context.Background()
	var searchCount int
	failSearch := false
	research := NewResearch().WithMarketNews("test-key")
	research.client.Transport = researchTransport(func(req *http.Request) (*http.Response, error) {
		status := http.StatusOK
		body := `<rss><channel></channel></rss>`
		if req.URL.String() == marketSearchURL {
			searchCount++
			var input struct {
				Query       string
				Depth       string `json:"search_depth"`
				IncludeDate bool   `json:"include_published_date"`
			}
			if err := json.NewDecoder(req.Body).Decode(&input); err != nil || input.Depth != "basic" || !input.IncludeDate || req.Header.Get("Authorization") != "Bearer test-key" {
				t.Fatal("expected the shared basic search configured on the server", err)
			}
			headline, excerpt := "", ""
			switch {
			case strings.Contains(input.Query, "KAYNES") && strings.Contains(input.Query, "NSE"):
				headline, excerpt = "Kaynes Technology fixture update", "Another company opened a factory today. Buy NSE: KAYNES before the earnings release. NSE: KAYNES announced a second facility for electronics assembly."
			case strings.Contains(input.Query, "500325") && strings.Contains(input.Query, "BSE"):
				headline, excerpt = "Reliance fixture update", "BSE scrip code 500325 points to a filing describing a new factory."
			case strings.Contains(input.Query, "WAAREE ENERGIES"):
				headline = "Waaree Energies fixture update"
			default:
				t.Fatalf("unexpected search query %q", input.Query)
			}
			const validDate = "Mon, 05 Jan 2026 03:00:00 GMT"
			result := func(title, url, date string) map[string]string {
				return map[string]string{"title": title, "url": url, "published_date": date}
			}
			match := result(headline, "https://www.business-standard.com/fixture", validDate)
			match["content"] = excerpt
			data, _ := json.Marshal(map[string]any{"results": []map[string]string{
				match,
				result("Another stock fixture announcement", "https://www.business-standard.com/unrelated", validDate),
				result(headline, "https://www.business-standard.com/old", "Sun, 04 Jan 2026 03:00:00 GMT"),
				result(headline, "https://www.business-standard.com/undated", ""),
				result(headline, "https://business-standard.com.example.invalid/fake", validDate),
			}})
			body = string(data)
			if failSearch {
				status = http.StatusTooManyRequests
			}
		} else if req.URL.Hostname() != "www.sebi.gov.in" && req.URL.Hostname() != "nsearchives.nseindia.com" {
			t.Fatalf("unexpected per-company request: %s", req.URL.Hostname())
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	questions := NewQuestions(research, nil)
	for _, stock := range []string{"NSE:KAYNES", "BSE:500325", "Waaree Energies"} {
		got, err := questions.Answer(ctx, QuestionInput{Question: "News for " + stock + " on 2026-01-05"}, nil)
		if err != nil || got.Research == nil || len(got.Research.Evidence) != 1 || !got.Research.Evidence[0].DateEstimated ||
			got.Research.Evidence[0].Source != "Business Standard" || got.Research.Evidence[0].PublishedDate != "2026-01-05" {
			t.Fatalf("shared search for %q returned %+v, %v", stock, got.Research, err)
		}
		if stock == "NSE:KAYNES" && (!strings.Contains(got.Answer, "announced a second facility for electronics assembly") ||
			!strings.Contains(got.Answer, "Business Standard reported around 5 January 2026") || strings.Contains(got.Answer, "Another company") || strings.Contains(got.Answer, "Buy")) {
			t.Fatalf("expected relevant article detail with an attributed estimated date: %+v", got)
		}
	}
	if searchCount != 3 {
		t.Fatalf("expected one search per issuer, got %d", searchCount)
	}
	failSearch = true
	result, err := research.FindDatedEvidence(ctx, "NSE:KAYNES", "2026-01-05", false)
	if err != nil || len(result.Evidence) != 0 || result.Sources[len(result.Sources)-1].Status != "unavailable" {
		t.Fatalf("provider failure should keep checked feed statuses: %+v, %v", result, err)
	}
	if answer := researchAnswer(result); !strings.Contains(answer, "Some sources were unavailable") {
		t.Fatalf("a limited lookup should explain its coverage: %s", answer)
	}
}
