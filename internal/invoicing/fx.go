package invoicing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/shopspring/decimal"
)

// FXRateQuote holds an exchange rate quote for invoicing and settlement.
type FXRateQuote struct {
	From      string `json:"from"`
	To        string `json:"to"`
	Rate      string `json:"rate"`
	Source    string `json:"source"`
	FetchedAt string `json:"fetched_at"`
}

var fallbackINR = map[string]string{
	"INR": "1.0000",
	"USD": "85.2500",
	"EUR": "90.1000",
	"GBP": "107.8000",
	"AED": "23.2100",
	"SGD": "63.4000",
	"AUD": "54.5000",
	"CAD": "60.2000",
}

var (
	fxMu    sync.Mutex
	fxCache = make(map[string]cachedFX)
)

type cachedFX struct {
	quote     FXRateQuote
	expiresAt time.Time
}

// FetchReferenceFXRate fetches a live reference rate (cached for 2h) with deterministic offline fallback.
func FetchReferenceFXRate(ctx context.Context, fromCurr, toCurr string) FXRateQuote {
	from := strings.ToUpper(strings.TrimSpace(fromCurr))
	to := strings.ToUpper(strings.TrimSpace(toCurr))
	if from == "" {
		from = "USD"
	}
	if to == "" {
		to = "INR"
	}
	if from == to {
		return FXRateQuote{From: from, To: to, Rate: "1.0000", Source: "par", FetchedAt: time.Now().UTC().Format(time.RFC3339)}
	}

	key := from + "_" + to
	fxMu.Lock()
	if hit, ok := fxCache[key]; ok && time.Now().Before(hit.expiresAt) {
		fxMu.Unlock()
		return hit.quote
	}
	fxMu.Unlock()

	reqCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, "https://open.er-api.com/v6/latest/"+from, nil)
	if err == nil {
		resp, doErr := (&http.Client{Timeout: 3 * time.Second}).Do(req)
		if doErr == nil {
			defer resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				var body struct {
					Result string                     `json:"result"`
					Rates  map[string]decimal.Decimal `json:"rates"`
				}
				if decErr := json.NewDecoder(resp.Body).Decode(&body); decErr == nil && body.Rates[to].IsPositive() {
					rateDec := body.Rates[to].Round(4)
					quote := FXRateQuote{
						From:      from,
						To:        to,
						Rate:      rateDec.StringFixed(4),
						Source:    "live_reference",
						FetchedAt: time.Now().UTC().Format(time.RFC3339),
					}
					fxMu.Lock()
					fxCache[key] = cachedFX{quote: quote, expiresAt: time.Now().Add(2 * time.Hour)}
					fxMu.Unlock()
					return quote
				}
			}
		}
	}

	fb := "85.2500"
	if to == "INR" {
		if v, ok := fallbackINR[from]; ok {
			fb = v
		}
	}
	return FXRateQuote{
		From:      from,
		To:        to,
		Rate:      fb,
		Source:    "indicative_fallback",
		FetchedAt: time.Now().UTC().Format(time.RFC3339),
	}
}
