package main

// MarketData holds all market inputs required for FCN pricing.
type MarketData struct {
	RiskFreeRate   float64     // continuously compounded risk-free rate (e.g. 0.05)
	Volatilities   []float64   // annualised implied vol per underlying (e.g. 0.28)
	Correlations   [][]float64 // n×n correlation matrix
	DividendYields []float64   // continuous dividend yield per underlying
}

// GetDummyMarketData returns hard-coded market data for demonstration purposes.
// For recognised tickers (AAPL, MSFT, GOOGL, etc.) specific values are used;
// any unknown ticker falls back to a generic 30 % vol / 0 % dividend yield.
// Pairwise correlations are sourced from the pairCorrTable; unknown pairs fall
// back to 0.55 (reasonable intra-equity default).
func GetDummyMarketData(tickers []string) MarketData {
	n := len(tickers)

	// ── Implied volatilities (annualised) ────────────────────────────────────
	volByTicker := map[string]float64{
		"AAPL":  0.28,
		"MSFT":  0.26,
		"GOOGL": 0.30,
		"META":  0.40,
		"AMZN":  0.32,
		"TSLA":  0.55,
		"NVDA":  0.50,
		"SPX":   0.18,
		"NDX":   0.22,
	}

	// ── Continuous dividend yields ───────────────────────────────────────────
	divByTicker := map[string]float64{
		"AAPL": 0.005,
		"MSFT": 0.007,
		"SPX":  0.015,
	}

	// ── Pairwise correlations (dummy, upper-triangle; symmetric by lookup) ───
	// Key order is alphabetical within each pair (e.g. always "AAPL|MSFT").
	pairCorrTable := map[string]float64{
		"AAPL|GOOGL": 0.72,
		"AAPL|META":  0.68,
		"AAPL|MSFT":  0.75,
		"AAPL|AMZN":  0.65,
		"AAPL|NVDA":  0.62,
		"AAPL|TSLA":  0.45,
		"AAPL|NDX":   0.88,
		"AAPL|SPX":   0.78,
		"GOOGL|MSFT": 0.74,
		"META|MSFT":  0.66,
		"AMZN|MSFT":  0.67,
		"MSFT|NVDA":  0.65,
		"MSFT|TSLA":  0.43,
		"MSFT|NDX":   0.87,
		"MSFT|SPX":   0.79,
		"GOOGL|META": 0.70,
		"AMZN|GOOGL": 0.69,
		"GOOGL|NVDA": 0.63,
		"GOOGL|TSLA": 0.44,
		"GOOGL|NDX":  0.85,
		"GOOGL|SPX":  0.76,
		"AMZN|META":  0.64,
		"META|NVDA":  0.61,
		"META|TSLA":  0.42,
		"META|NDX":   0.82,
		"META|SPX":   0.72,
		"AMZN|NVDA":  0.60,
		"AMZN|TSLA":  0.41,
		"AMZN|NDX":   0.83,
		"AMZN|SPX":   0.74,
		"NVDA|TSLA":  0.50,
		"NDX|NVDA":   0.80,
		"NVDA|SPX":   0.70,
		"NDX|TSLA":   0.65,
		"SPX|TSLA":   0.55,
		"NDX|SPX":    0.95,
	}

	// pairKey returns the canonical lookup key for two tickers (alphabetical order).
	pairKey := func(a, b string) string {
		if a > b {
			a, b = b, a
		}
		return a + "|" + b
	}

	vols := make([]float64, n)
	divs := make([]float64, n)
	for i, t := range tickers {
		if v, ok := volByTicker[t]; ok {
			vols[i] = v
		} else {
			vols[i] = 0.30 // generic fallback
		}
		if d, ok := divByTicker[t]; ok {
			divs[i] = d
		}
	}

	// ── Correlation matrix ───────────────────────────────────────────────────
	corr := make([][]float64, n)
	for i := range corr {
		corr[i] = make([]float64, n)
		for j := range corr[i] {
			if i == j {
				corr[i][j] = 1.0
			} else if rho, ok := pairCorrTable[pairKey(tickers[i], tickers[j])]; ok {
				corr[i][j] = rho
			} else {
				corr[i][j] = 0.55 // generic equity-pair fallback
			}
		}
	}

	return MarketData{
		RiskFreeRate:   0.03, // 3 % USD risk-free rate (dummy)
		Volatilities:   vols,
		Correlations:   corr,
		DividendYields: divs,
	}
}
