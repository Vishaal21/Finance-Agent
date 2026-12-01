package service

import "testing"

func TestPiperSpokenText(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{
			"Unrealized P/L is +₹302.40 (+12.74%). Current value is ₹17,522.40.",
			"Unrealized profit or loss is plus three hundred two rupees and forty paise (plus twelve point seven four percent). Current value is seventeen thousand five hundred twenty two rupees and forty paise.",
		},
		{"FMCG fell −0.64%. The value difference is −₹86.40.", "F M C G fell minus zero point six four percent. The value difference is minus eighty six rupees and forty paise."},
		{"₹1,23,456.00 is 2.05 percent. The fee is 1.50 rupees.", "one lakh twenty three thousand four hundred fifty six rupees is two point zero five percent. The fee is one rupee and fifty paise."},
		{"As of 15:30 IST, ARBOR trades at ₹745.20.", "As of 15:30 IST, ARBOR trades at seven hundred forty five rupees and twenty paise."},
	} {
		if got := piperSpokenText(tc.input); got != tc.want {
			t.Errorf("unexpected input to Piper\n got %q\nwant %q", got, tc.want)
		}
	}
}
