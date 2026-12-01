package service

import (
	"context"
	"encoding/xml"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var penaltyAmount = regexp.MustCompile(`^[1-9][0-9]*(\.[0-9]{1,2})?$`)

func isNSEStructuredFiling(link string) bool {
	u, err := url.Parse(link)
	return err == nil && u.Scheme == "https" && u.Host == "nsearchives.nseindia.com" &&
		u.User == nil && strings.HasPrefix(u.Path, "/corporate/xbrl/") && strings.HasSuffix(u.Path, ".xml")
}

// The RSS item identifies the issuer, date and original XML. Read only the
// checked penalty fields needed for the answer and leave other filings as RSS summaries.
func (r Research) nseFilingDetails(ctx context.Context, evidence ResearchEvidence, issuer string) string {
	if !isNSEStructuredFiling(evidence.URL) {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, evidence.URL, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", researchUserAgent)
	req.Header.Set("Accept", "application/xml, text/xml")
	resp, err := r.client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	var filing struct {
		Issuer     string `xml:"NameOfTheCompany"`
		ReportDate string `xml:"DateOfReport"`
		Action     string `xml:"TypeOfActionsTakenOrOrdersPassed"`
		Amount     string `xml:"AmountOfFineOrPenalty"`
		Response   string `xml:"ActionsTakenByListedCompanyWithRespectToTheCommunicationForActionsTakenOrOrdersPassed"`
	}
	if err := xml.NewDecoder(io.LimitReader(resp.Body, 128<<10)).Decode(&filing); err != nil ||
		filingIssuerName(filing.Issuer) != filingIssuerName(issuer) || filing.ReportDate != evidence.PublishedDate ||
		!strings.EqualFold(strings.TrimSpace(filing.Action), "Imposition of fine or penalty") {
		return ""
	}
	amount := strings.TrimSpace(filing.Amount)
	if amount == "0" || len(amount) > 18 || !penaltyAmount.MatchString(amount) {
		return ""
	}
	whole, decimals, _ := strings.Cut(amount, ".")
	detail := issuer + " disclosed a penalty of " + formatRupees(whole+"."+(decimals + "00")[:2]) + "."
	if strings.EqualFold(cleanResearchText(filing.Response), "The Company intends to file an appeal against the Order.") {
		detail += " The company says it intends to appeal."
	}
	return detail
}
