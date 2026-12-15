package ai

import "strings"

// Prices as published on PriceDate, in dollars per million tokens. They change:
// an estimate always gives the tokens, and a price only for a model known here.
const PriceDate = "2026-12-13"

type price struct{ in, out float64 }

var claudePrices = map[string]price{
	"claude-opus-5-5":   {4, 20},
	"claude-sonnet-5-5": {2, 10},
	"claude-haiku-5-5":  {0.10, 0.50},
	"claude-fable-5-2":  {8, 40},
}

// cost of a use, in dollars; false when the model's price is not known.
func (c config) cost(u Usage) (float64, bool) {
	if c.home() {
		return 0, true
	}
	p, ok := claudePrices[c.model]
	if c.provider != ProviderClaude || !ok {
		return 0, false
	}
	return (float64(u.Input)*p.in + float64(u.Output)*p.out) / 1e6, true
}

const (
	batchPictures = 40
	batchTexts    = 80
	// What a batch costs before its lines, and a line besides its own words.
	tokensBatch = 900
	tokensLine  = 12
	// An answered line: what was read, its translation, the form around, and the
	// share of the model's thinking. 34 measured on S03E02 with Opus 5.5 (ADR 0069):
	// the estimate stays above, the bill should not surprise.
	tokensAnswer = 50
)

// pictureTokens is what a picture counts for: one for each square of 28 pixels.
func pictureTokens(wide, high int) int64 { return int64((wide+27)/28) * int64((high+27)/28) }

func textTokens(s string) int64 { return int64(len([]rune(s))/3 + 1) }

// estimate is what a job should use, before any call.
func estimate(lines []entry) Usage {
	var u Usage
	if len(lines) == 0 {
		return u
	}
	per := batchTexts
	for _, l := range lines {
		u.Input += tokensLine
		if l.Wide > 0 {
			per = batchPictures
			u.Input += pictureTokens(l.Wide, l.High)
		} else {
			u.Input += textTokens(l.Text)
		}
		u.Output += tokensAnswer
	}
	u.Input += int64((len(lines)+per-1)/per) * tokensBatch
	return u
}

// cloudModel tells the models an Ollama at home hands to its makers' machines.
func cloudModel(name string) bool { return strings.HasSuffix(name, "cloud") }
