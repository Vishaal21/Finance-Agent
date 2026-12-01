package service

const nseAnnouncementsFeed = "https://nsearchives.nseindia.com/content/RSS/Online_announcements.xml"
const researchUserAgent = "PortfolioLens/1.0"

type researchSource struct {
	name    string
	kind    string
	siteURL string
	feedURL string
	symbols []string
}

// Add publisher-provided feeds here. Reference URLs are shown to readers.
var researchSources = []researchSource{
	{name: "NSE", kind: "filing", siteURL: "https://www.nseindia.com/companies-listing/corporate-filings-announcements", feedURL: nseAnnouncementsFeed},
	{name: "BSE", kind: "exchange", siteURL: "https://www.bseindia.com/corporates/ann.html"},
	{name: "Moneycontrol", kind: "news", siteURL: "https://www.moneycontrol.com/news/business/markets/"},
	{name: "SEBI", kind: "regulator", siteURL: "https://www.sebi.gov.in/rss.html", feedURL: "https://www.sebi.gov.in/sebirss.xml"},
	{name: "RBI", kind: "regulator", siteURL: "https://www.rbi.org.in/Scripts/rss.aspx",
		feedURL: "https://rbi.org.in/pressreleases_rss.xml",
		symbols: []string{"AXISBANK", "HDFCBANK", "ICICIBANK", "INDUSINDBK", "KOTAKBANK", "SBIN"}},
}
