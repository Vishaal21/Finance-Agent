package service

import (
	"regexp"
	"strings"
)

type FinanceSource struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

type financeLesson struct {
	source FinanceSource
	facts  string
}

const sebiFactorsURL = "https://investor.sebi.gov.in/investment-thingsbeforeinv.html"
const sebiRiskURL = "https://investor.sebi.gov.in/investment_risk_managment.html"

var financeLessons = map[string]financeLesson{
	"diversification": {
		source: FinanceSource{"SEBI Investor · How to manage investment risks", sebiRiskURL},
		facts:  "Diversification means spreading exposure so that one investment has less influence on your overall results. Holding several stocks can still leave you exposed to the same industry or market. A broad market decline can affect even a diversified portfolio.",
	},
	"compounding": {
		source: FinanceSource{"SEBI Investor · Understanding compounding", "https://investor.sebi.gov.in/moneymatters-powerofcom.html"},
		facts:  "Compounding is when earnings that stay invested can earn more over time. The result depends on how long the money stays invested and the returns actually earned. With shares, returns vary and the investment can lose value.",
	},
	"liquidity": {
		source: FinanceSource{"SEBI Investor · Factors to consider before investing", sebiFactorsURL},
		facts:  "Liquidity describes how easily you can turn an investment into cash. An investment can be hard to sell quickly at its quoted price. That matters if you need money by a particular date.",
	},
	"risk": {
		source: FinanceSource{"SEBI Investor · How to manage investment risks", sebiRiskURL},
		facts:  "Investment risk includes the chance that an investment loses value or becomes hard to sell when needed. Check how much depends on one company and whether a drop would affect the goal you are investing for.",
	},
	"time_horizon": {
		source: FinanceSource{"SEBI Investor · Factors to consider before investing", sebiFactorsURL},
		facts:  "Your investment time horizon is how long you can leave the money invested before you expect to need it. Start with the goal and the earliest date you might need the money. A drop close to that date means there is less time to wait it out.",
	},
	"budgeting": {
		source: FinanceSource{"SEBI Investor · Money matters", "https://investor.sebi.gov.in/moneymatters.html"},
		facts:  "A budget is a plan for how you will save and spend your income. Start by listing what comes in, the expenses you need to cover, and the amount you want to put aside for your goals. Compare the plan with what you actually spend.",
	},
	"inflation": {
		source: FinanceSource{"SEBI Investor · Money matters", "https://investor.sebi.gov.in/moneymatters.html"},
		facts:  "Inflation is a general rise in prices. If prices rise, the same amount of money buys less. That is why it helps to think about what your savings will buy when you need them.",
	},
	"borrowing": {
		source: FinanceSource{"SEBI Investor · Money matters", "https://investor.sebi.gov.in/moneymatters.html"},
		facts:  "When comparing loans, look beyond the monthly payment. Check the total cost, the period you will be repaying it, and whether the payments fit your budget. Borrowing is a commitment to repay money you receive now.",
	},
}

var educationQuestion = regexp.MustCompile(`^(?:what (?:is|does|do)|how (?:does|do)|explain|define|tell me about)\b`)
var currentFinanceQuestion = regexp.MustCompile(`(?i)\b(?:today|latest|current|right now|this (?:week|month|year)|last (?:week|month|year)|\d{4}-\d{2}-\d{2})\b`)

func directEducation(question string) string {
	if !educationQuestion.MatchString(question) || currentFinanceQuestion.MatchString(question) {
		return ""
	}
	for _, term := range []struct{ word, topic string }{
		{"diversification", "diversification"}, {"diversifying", "diversification"},
		{"compounding", "compounding"}, {"compound interest", "compounding"},
		{"liquidity", "liquidity"}, {"investment risk", "risk"}, {"time horizon", "time_horizon"},
		{"budget", "budgeting"}, {"inflation", "inflation"}, {"borrowing", "borrowing"}, {"loan", "borrowing"},
	} {
		if strings.Contains(question, term.word) {
			return term.topic
		}
	}
	return ""
}

func answerEducation(topic string) QuestionReply {
	lesson, exists := financeLessons[topic]
	if !exists {
		return QuestionReply{Answer: "Which part of investing would you like to understand better? For example, you can ask about diversification, liquidity, or how long to plan for."}
	}
	return QuestionReply{Answer: lesson.facts, Sources: []FinanceSource{lesson.source}}
}
