// Package cost converts token usage into approximate money using configured
// per-million rates. It never guesses prices: with rates unset the feature is
// disabled and callers must not display a number.
package cost

import "github.com/ChenXu233/Chiral-Recall/internal/types"

const perMillion = 1_000_000

// Pricing holds per-million-token rates in one currency.
type Pricing struct {
	Currency        string  `json:"currency"`
	InputPerM       float64 `json:"input_per_m"`
	CachedInputPerM float64 `json:"cached_input_per_m"`
	CacheWritePerM  float64 `json:"cache_write_per_m"`
	OutputPerM      float64 `json:"output_per_m"`
}

// Enabled reports whether the configured rates are complete enough to price a
// request. Cache-write tokens fall back to the input rate when unset.
func (p Pricing) Enabled() bool {
	return p.InputPerM > 0 && p.CachedInputPerM > 0 && p.OutputPerM > 0
}

func (p Pricing) currency() string {
	if p.Currency == "" {
		return "USD"
	}
	return p.Currency
}

// Breakdown is the approximate cost of one usage record.
type Breakdown struct {
	Currency            string  `json:"currency"`
	Actual              float64 `json:"actual"`
	Full                float64 `json:"full"`
	Saved               float64 `json:"saved"`
	Wasted              float64 `json:"wasted"`
	PromptTokens        int     `json:"prompt_tokens"`
	CachedInputTokens   int     `json:"cached_input_tokens"`
	CacheWriteTokens    int     `json:"cache_write_tokens"`
	UncachedInputTokens int     `json:"uncached_input_tokens"`
	OutputTokens        int     `json:"output_tokens"`
}

// ForUsage prices a usage record. "Full" is the same tokens at the normal input
// rate (no cache); "wasted" is the extra spend versus a full cache hit. All
// values are approximate and provider invoices remain authoritative.
func ForUsage(p Pricing, usage *types.Usage) Breakdown {
	breakdown := Breakdown{Currency: p.currency()}
	if usage == nil {
		return breakdown
	}
	prompt := usage.InputTokens
	cached := usage.CachedInputTokens
	if cached > prompt {
		cached = prompt
	}
	creation := usage.CacheCreationInputTokens
	if creation > prompt-cached {
		creation = prompt - cached
	}
	uncached := prompt - cached - creation
	if uncached < 0 {
		uncached = 0
	}

	breakdown.PromptTokens = prompt
	breakdown.CachedInputTokens = cached
	breakdown.CacheWriteTokens = creation
	breakdown.UncachedInputTokens = uncached
	breakdown.OutputTokens = usage.OutputTokens
	if !p.Enabled() {
		return breakdown
	}

	inputRate := p.InputPerM / perMillion
	cachedRate := p.CachedInputPerM / perMillion
	writeRate := p.CacheWritePerM
	if writeRate <= 0 {
		writeRate = p.InputPerM
	}
	writeRate /= perMillion
	outputRate := p.OutputPerM / perMillion

	breakdown.Actual = float64(uncached)*inputRate +
		float64(cached)*cachedRate +
		float64(creation)*writeRate +
		float64(usage.OutputTokens)*outputRate
	breakdown.Full = float64(prompt)*inputRate + float64(usage.OutputTokens)*outputRate
	if fullCached := float64(prompt)*cachedRate + float64(usage.OutputTokens)*outputRate; breakdown.Actual > fullCached {
		breakdown.Wasted = breakdown.Actual - fullCached
	}
	if breakdown.Full > breakdown.Actual {
		breakdown.Saved = breakdown.Full - breakdown.Actual
	}
	return breakdown
}

// Summarize prices aggregate session counters.
func Summarize(p Pricing, session *types.Session) Breakdown {
	if session == nil {
		return Breakdown{Currency: p.currency()}
	}
	return ForUsage(p, &types.Usage{
		InputTokens:              session.InputTokens,
		OutputTokens:             session.OutputTokens,
		CachedInputTokens:        session.CachedInputTokens,
		CacheCreationInputTokens: session.CacheCreationInputTokens,
	})
}
