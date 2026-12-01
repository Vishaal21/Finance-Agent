package service

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	spokenPnL           = regexp.MustCompile(`(?i)\bP\s*/\s*L\b`)
	spokenFMCG          = regexp.MustCompile(`(?i)\bFMCG\b`)
	spokenFinanceNumber = regexp.MustCompile(`[+−-]?₹\s*[+−-]?[0-9][0-9,]*(?:\.[0-9]+)?|[+−-]?[0-9][0-9,]*(?:\.[0-9]+)?(?:\s*%|\s+(?i:percent|rupees?|paise)\b)`)
	spokenAbbreviations = strings.NewReplacer("₹", " rupees ", "%", " percent")
)

func piperSpokenText(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	text = spokenPnL.ReplaceAllString(text, "profit or loss")
	text = spokenFMCG.ReplaceAllString(text, "F M C G")
	text = spokenFinanceNumber.ReplaceAllStringFunc(text, speakFinanceNumber)
	return strings.Join(strings.Fields(spokenAbbreviations.Replace(text)), " ")
}

func speakFinanceNumber(text string) string {
	number, unit := text, ""
	if strings.Contains(text, "₹") {
		number, unit = strings.ReplaceAll(text, "₹", ""), "rupees"
	} else if strings.HasSuffix(text, "%") {
		number, unit = strings.TrimSuffix(text, "%"), "percent"
	} else {
		number, unit, _ = strings.Cut(text, " ")
		unit = strings.ToLower(strings.TrimSpace(unit))
	}

	number = strings.ReplaceAll(strings.TrimSpace(number), ",", "")
	sign := ""
	switch {
	case strings.HasPrefix(number, "+"):
		sign, number = "plus ", number[1:]
	case strings.HasPrefix(number, "-"):
		sign, number = "minus ", number[1:]
	case strings.HasPrefix(number, "−"):
		sign, number = "minus ", strings.TrimPrefix(number, "−")
	}

	whole, fraction, _ := strings.Cut(number, ".")
	value, err := strconv.ParseUint(whole, 10, 64)
	if err != nil {
		return text
	}
	words := indianNumberWords(value)
	if unit == "rupee" || unit == "rupees" {
		if value == 1 {
			unit = "rupee"
		} else {
			unit = "rupees"
		}
		if len(fraction) <= 2 {
			paise, _ := strconv.ParseUint((fraction + "00")[:2], 10, 64)
			amount := words + " " + unit
			if paise > 0 {
				amount += " and " + indianNumberWords(paise) + " paise"
			}
			return sign + amount
		}
	}
	if fraction != "" {
		words += " point"
		for _, digit := range fraction {
			words += " " + spokenSmallNumbers[digit-'0']
		}
	}
	return sign + words + " " + unit
}

var spokenSmallNumbers = [...]string{
	"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine",
	"ten", "eleven", "twelve", "thirteen", "fourteen", "fifteen", "sixteen", "seventeen", "eighteen", "nineteen",
}

func indianNumberWords(n uint64) string {
	for _, scale := range []struct {
		value uint64
		name  string
	}{{10000000, "crore"}, {100000, "lakh"}, {1000, "thousand"}, {100, "hundred"}} {
		if n >= scale.value {
			words := indianNumberWords(n/scale.value) + " " + scale.name
			if rest := n % scale.value; rest != 0 {
				words += " " + indianNumberWords(rest)
			}
			return words
		}
	}
	if n < 20 {
		return spokenSmallNumbers[n]
	}
	tens := [...]string{"", "", "twenty", "thirty", "forty", "fifty", "sixty", "seventy", "eighty", "ninety"}
	words := tens[n/10]
	if n%10 != 0 {
		words += " " + spokenSmallNumbers[n%10]
	}
	return words
}
