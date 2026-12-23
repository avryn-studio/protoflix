package llm

// Prices as published on PriceDate, in dollars per million tokens. They change: an
// estimate always gives the tokens, and a price only for a model known here.
const PriceDate = "2026-12-23"

type price struct{ in, out float64 }

var prices = map[string]map[string]price{
	ProviderClaude: {
		"claude-opus-5-6":   {4, 20},
		"claude-opus-5-5":   {4, 20},
		"claude-sonnet-5-6": {2, 10},
		"claude-sonnet-5-5": {2, 10},
		"claude-haiku-5-5":  {0.10, 0.50},
		"claude-fable-5-2":  {8, 40},
	},
	ProviderOpenAI: { // requests of less than 272,000 tokens
		"gpt-6.3-astra": {8, 40},
		"gpt-6.2-sol":   {2, 10},
		"gpt-6.1-terra": {1, 5},
		"gpt-6-luna":    {0.10, 0.50},
	},
}

// Cost of a use, in dollars; false when the model's price is not known.
func (c Config) Cost(u Usage) (float64, bool) {
	if c.Home() {
		return 0, true
	}
	p, ok := prices[c.Provider][c.Model]
	return (float64(u.Input)*p.in + float64(u.Output)*p.out) / 1e6, ok
}
