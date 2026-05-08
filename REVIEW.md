# FCN Pricer Review

## Model Overview

The pricer values a Fixed Coupon Note (FCN) via Monte Carlo simulation using correlated Geometric Brownian Motion (GBM). It handles cash and physical settlement, a European worst-of barrier at maturity, an optional autocall (knock-out) feature, business-day-adjusted schedules, and issuer markup. Delta is computed by central finite difference.

---

## Missing or Simplified Pricing Factors

### 1. Flat Volatility — No Smile or Term Structure

**Current behaviour:** A single annualised implied vol constant is applied per underlying for all tenors and all moneyness levels (`Volatilities []float64`).

**Impact:** The barrier option component (short a down-and-in put on the worst-of) is highly sensitive to the downside skew. Using a flat vol materially overprices the barrier protection because real equity vol surfaces have a pronounced negative skew. The coupon leg is largely unaffected, but the barrier leg — often the dominant risk — can be mispriced by several hundred basis points.

**Fix:** Ingest a per-underlying vol surface (e.g., as a grid of `(strike, tenor) → implied vol`) and interpolate the local vol or a calibrated stochastic vol model (Heston, SABR) at each simulation step.

---

### 2. Flat Risk-Free Rate — No Yield Curve Term Structure

**Current behaviour:** A single flat continuously-compounded rate (`RiskFreeRate float64`) is used for both the GBM drift and all discount factors `exp(-r × t)`.

**Impact:** For notes with tenors beyond 1 year, or in steeply sloped rate environments (e.g., 2022–2023 USD), a flat rate misprices discount factors on later payment dates. The drift of each underlying also deviates from the true forward rate for each period.

**Fix:** Replace `RiskFreeRate` with a bootstrapped zero-coupon curve (a `[]TenorRate` slice). Use `P(0,t) = exp(-z(t) × t)` for discounting and the forward rate between observation steps for GBM drift.

---

### 3. No Issuer Credit Spread / Funding Curve

**Current behaviour:** No credit or funding spread is applied to discounting. The fair value is computed purely on a risk-free basis.

**Impact:** An FCN is an unsecured obligation of the issuing bank. Investors bear issuer credit risk. Omitting the credit spread underestimates the yield required by the market, so the note is overvalued relative to what an investor would actually pay. A typical AA bank issuer spread on 1-year USD notes is 30–100 bps.

**Fix:** Add an `IssuerSpread float64` field to `MarketData` and discount each payment with `exp(-(r + s) × t)`. More accurately, use the issuer's CDS-implied or bond-implied survival probability curve.

---

### 4. Continuous vs Discrete Dividends

**Current behaviour:** Dividends are modelled as a continuous yield (`DividendYields []float64`) in the GBM drift `r - q - ½σ²`.

**Impact:** Large US equity names (AAPL, MSFT, etc.) pay quarterly cash dividends. Near ex-dividend dates the spot price drops discretely. This matters most when an observation date falls shortly after an ex-date: the continuous model smears the dividend over time, distorting the worst-of performance calculation.

**Fix:** Add a `Dividends [][]DividendEvent` field (ex-date, amount per share) to `MarketData`. In `simulateStep`, apply a discrete price reduction `S → S - D/S₀` at each ex-date crossed within the time step, and set the continuous dividend yield to zero (or to the residual non-forecasted portion).

---

### 5. No Borrow / Repo Cost

**Current behaviour:** The hedging cost of maintaining a short delta position (borrowing shares) is not reflected.

**Impact:** The issuer delta-hedges by selling short the worst-of underlying. Borrow rates for in-demand stocks (e.g., NVDA, TSLA during high short-interest periods) can be 1–5 % annualised. This cost enters the forward price and therefore the drift of the hedged portfolio, reducing the fair value of the barrier redemption.

**Fix:** Add `BorrowRates []float64` to `MarketData` and update the drift to `r - q - b - ½σ²` where `b` is the borrow rate.

---

### 6. European-Only Barrier — No Continuous / Daily Observation

**Current behaviour:** The knock-in barrier is observed only at maturity (`worstOf >= resolved.BarrierLevel` evaluated in the last schedule event).

**Impact:** Many real FCNs use a continuous barrier (observed daily or intraday). A continuously-observed barrier is easier to breach and therefore worth less capital protection. A European barrier can be 10–30 % more expensive than a continuously-observed barrier at the same level for typical 1-year, 0.75 barrier structures.

**Fix:** Add a `BarrierObservation string` field (`"european"` / `"daily"` / `"continuous"`) to `RFQ`. For daily observation, check the barrier at each business day within the simulation; for continuous observation, use the analytic reflection principle or fine sub-steps within each period.

---

### 7. Missing Greeks: Vega, Theta, Rho, Gamma, Correlation Sensitivity

**Current behaviour:** Only per-underlying delta is computed via central finite difference.

**Impact:** Risk management requires a fuller Greeks set for hedging:

| Greek | Risk | Typical Hedge Instrument |
|-------|------|--------------------------|
| Vega | Vol moves | Vanilla options (straddles/strangles) |
| Gamma | Large spot moves | Short-dated vanilla options |
| Theta | Time decay | Managed via daily P&L roll |
| Rho | Interest-rate moves | Interest-rate swaps / SOFR futures |
| Correlation delta | Correlation moves | Worst-of / correlation swaps |
| Dividend delta | Dividend changes | Dividend futures / OTC swaps |

**Fix:** Compute each Greek by bumping the relevant `MarketData` field and re-running `simulateFCN`, reusing the same random seed for noise cancellation:
- Vega: bump `Volatilities[i]` by ±1 vol point
- Rho: bump `RiskFreeRate` by ±1 bp
- Correlation delta: bump `Correlations[i][j]` by ±1 %
- Theta: advance `TradeDate` by 1 calendar day

---

### 8. No Accrued Coupon / Clean Price Decomposition

**Current behaviour:** `FairValue` is the full (dirty) present value inclusive of any coupon that has accrued since the last observation date.

**Impact:** For secondary market trading or mid-life re-pricing of an in-force FCN, the market convention is to quote the clean price (dirty price minus accrued coupon). Without this decomposition the price cannot be directly compared to a secondary market quote.

**Fix:** Compute `AccruedCoupon = CouponRate × (days since last observation / 365.25) × Notional` and expose `CleanValue = FairValue - AccruedCoupon` in `PriceResult`.

---

### 9. Day Count Convention Fixed at ACT/365.25

**Current behaviour:** All accrual fractions and year fractions use `ACT/365.25` (`dayCountBasis = 365.25`).

**Impact:** USD-denominated structured notes often use ACT/360 for the coupon day count (following money-market convention), while the discounting uses ACT/365 or ACT/ACT. Using the wrong convention produces a systematic error in coupon amounts (ACT/365.25 vs ACT/360 differs by ~1.39 % in the absolute coupon per period).

**Fix:** Add a `DayCountConvention string` field to `RFQ` (`"ACT/365"`, `"ACT/360"`, `"30/360"`, `"ACT/ACT"`) and route `yearFraction` through the selected convention.

---

### 10. Quanto / FX Risk Not Handled

**Current behaviour:** The pricer assumes all underlyings are denominated in the note's `Currency`.

**Impact:** An FCN denominated in USD on, say, a Euro Stoxx 50 or Nikkei underlying involves a quanto adjustment. Without it, the GBM drift is wrong (missing the FX correlation term `ρ_{S,FX} × σ_S × σ_FX`) and the discount currency is inconsistent.

**Fix:** Add `UnderlyingCurrency string` per `Underlying`. If it differs from `RFQ.Currency`, add an `FXVol float64` and `FXCorrelation float64` per underlying to `MarketData` and apply the quanto drift adjustment `−ρ_{S,FX} × σ_S × σ_FX × dt`.

---

### 11. No Monte Carlo Variance Reduction

**Current behaviour:** Plain pseudo-random GBM paths (`rand.NormFloat64`, fixed seed 42).

**Impact:** At 100,000 simulations the standard error of a typical 1-year FCN is approximately ±0.1–0.2 % of notional (i.e., ±$1,000–$2,000 on a $1 M note). Variance reduction can achieve the same precision with 10× fewer paths.

**Recommended techniques:**
- **Antithetic variates:** for each path z, also simulate −z; average the two payoffs.
- **Quasi-random (Sobol) sequences:** low-discrepancy sequences reduce MC error from O(1/√N) to O((log N)^d / N).
- **Control variate:** use the geometric average basket (which has a closed-form solution) as a control for the worst-of.

---

### 12. Correlation Matrix Not Validated as Positive Semi-Definite

**Current behaviour:** `cholesky()` clips small diagonal values to `1e-15` but does not validate that the input matrix is PSD before decomposition.

**Impact:** A user-supplied correlation matrix that is not PSD (possible when correlations are estimated on different windows or stressed) produces a silently incorrect Cholesky factor, leading to wrong simulation paths and incorrect prices.

**Fix:** Add a PSD check before `cholesky()`. If the matrix fails, apply the nearest-PSD projection (Higham's algorithm) and log a warning.

---

## Market Data: How to Source or Calculate Each Input

### Risk-Free Rate (Yield Curve)

| Tenor | Source | Details |
|-------|--------|---------|
| Overnight–1M | FRED API | Series `SOFR` (daily SOFR), `DFF` (Fed Funds) |
| 1M–2Y | CME SOFR futures | Front-month to 2-year strip; convert futures prices to zero rates |
| 2Y–30Y | USD SOFR OIS swaps | Obtain mid-market swap rates from Bloomberg (`YCSW0023 Index`) or FRED treasury series `DGS2`–`DGS30` as a proxy |

Bootstrap the zero curve with linear interpolation in log-discount-factor space.

**Free endpoint (FRED):**
```
GET https://api.stlouisfed.org/fred/series/observations
    ?series_id=SOFR&api_key=<KEY>&file_type=json
```

---

### Implied Volatility Surface

| Source | Coverage | Cost |
|--------|----------|------|
| CBOE LiveVol / Datashop | Full US equity options surface, tick data | Paid |
| OptionsDX | End-of-day US equity options chain | Free tier available |
| Yahoo Finance options chain | ATM implied vol per expiry | Free (unofficial) |
| Bloomberg OVDV | Full vol surface per underlying, any exchange | Paid |

**Practical free approach (Python):**
```python
import yfinance as yf
ticker = yf.Ticker("AAPL")
chain = ticker.option_chain("2027-06-20")   # target expiry closest to note maturity
# Interpolate IV at the relevant strike (barrier level × spot) from chain.puts.impliedVolatility
```

For a proper surface: collect option chains at 3–5 expiries straddling the note tenor; fit SABR or SVI to each expiry slice; interpolate in time.

---

### Dividend Yields / Forecasted Dividends

| Approach | Source |
|----------|--------|
| Historical continuous yield | Compute `ln(1 + D/S)` summed over trailing 12 months from Yahoo Finance dividend history |
| Forward dividend schedule | Bloomberg `DVD` function, Refinitiv Workspace, FactSet |
| Free forecasted dividends | Macrotrends, Simply Wall St (web scrape) |

**Python (historical continuous yield):**
```python
import yfinance as yf
hist = yf.Ticker("AAPL").history(period="1y", auto_adjust=False)
total_divs = hist["Dividends"].sum()
avg_price = hist["Close"].mean()
continuous_yield = total_divs / avg_price  # approximate
```

For discrete dividend events use `yf.Ticker("AAPL").dividends` to get per-share amounts with ex-dates.

---

### Correlations

**Historical correlation (most common):**
```python
import yfinance as yf, pandas as pd, numpy as np

tickers = ["AAPL", "MSFT", "GOOGL"]
prices = yf.download(tickers, period="1y")["Adj Close"]
log_returns = np.log(prices / prices.shift(1)).dropna()
corr_matrix = log_returns.corr().values  # Pearson; use 252-day rolling window
```

**Implied correlation (advanced):**
- Can be extracted from quanto options or correlation swaps; generally requires Bloomberg or dealer quotes.
- Alternatively, use the VIX–VXN spread or index vs component vol ratios as a proxy for market-implied correlation.

**Regularisation:** Apply Ledoit-Wolf shrinkage or eigenvalue clipping to ensure the historical matrix is PSD before use.

---

### Spot Prices

```python
import yfinance as yf
spot = yf.Ticker("AAPL").fast_info["last_price"]
```

Alternatively use:
- **Polygon.io REST API** (`/v2/last/trade/{ticker}`) — free tier available
- **Alpha Vantage** (`GLOBAL_QUOTE` endpoint) — free API key

---

### Borrow / Repo Rates

Borrow rates are generally proprietary and not publicly available:
- **Interactive Brokers API** exposes `shortableShares` and indicative borrow rates via the TWS API for IBKR account holders.
- **FIS Astec Analytics** or **Broadridge** provide securities finance data (paid).
- As a rough proxy, use the put-call parity implied repo: `r_borrow = r_risk_free - (C - P - S + K·e^{-rT}) / (S·T)` from at-the-money option prices.

---

### Summary Table

| Market Data Input | Field in `MarketData` | Recommended Free Source | Recommended Paid Source |
|-------------------|-----------------------|------------------------|------------------------|
| Risk-free rates (curve) | `RiskFreeRate` (should become `ZeroCurve`) | FRED (`SOFR`, `DGS*`) | Bloomberg `YCSW0023` |
| Implied vol surface | `Volatilities` (should become `VolSurface`) | Yahoo Finance options chain, OptionsDX | Bloomberg `OVDV`, CBOE LiveVol |
| Dividend yields | `DividendYields` | `yfinance` dividend history | Bloomberg `DVD`, FactSet |
| Discrete dividends | _(missing)_ | `yfinance` dividend schedule | Bloomberg `DVD` |
| Correlations | `Correlations` | Compute from `yfinance` price history | Bloomberg `CORR`, Refinitiv |
| Spot prices | _(in RFQ)_ | `yfinance`, Polygon.io | Bloomberg `LAST_PRICE` |
| Borrow rates | _(missing)_ | IBKR TWS API (account needed) | FIS Astec Analytics |
| Issuer credit spread | _(missing)_ | FRED corporate bond spreads (`BAMLC0A1CAAASW`) | Bloomberg CDS `CDSW` |

---

## Priority Recommendations

1. **High impact, moderate effort:** Replace flat vol with ATM vol per tenor (at minimum add a vol term structure). This is the single biggest pricing accuracy improvement for a barrier product.
2. **High impact, low effort:** Add issuer credit spread to the discount rate.
3. **Medium impact, low effort:** Add vega and rho to the `Greeks` struct.
4. **Medium impact, moderate effort:** Add PSD validation and nearest-PSD correction for the correlation matrix.
5. **Medium impact, moderate effort:** Implement antithetic variates to halve MC standard error at no computational cost.
6. **Lower impact, high effort:** Full vol surface + local/stochastic vol model, continuous barrier observation, discrete dividends.
