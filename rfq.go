package main

const dateLayout = "2006-01-02"

// Underlying represents a single underlier referenced by the FCN.
type Underlying struct {
	Ticker       string  `json:"ticker"`
	InitialPrice float64 `json:"initial_price"` // fixing price on the trade/inception date
	CurrentPrice float64 `json:"current_price"` // today's market price (equals InitialPrice for a new trade)
}

// KnockOutFeature defines the optional autocall / knock-out clause.
// At each KO observation date, if the worst-of underlying performance
// (current / initial) is at or above Level, the note terminates early and the
// investor receives the full notional plus the coupon for that period.
type KnockOutFeature struct {
	Level                float64 `json:"level"`                           // KO trigger as fraction of initial, e.g. 1.0 = at-par
	ObservationFrequency string  `json:"observation_frequency,omitempty"` // monthly|quarterly|semi-annual|annual; defaults to CouponFrequency
}

// ScheduleEntry describes a single coupon/observation period.
type ScheduleEntry struct {
	ObservationDate string  `json:"observation_date"`
	PaymentDate     string  `json:"payment_date"`
	AccrualFraction float64 `json:"accrual_fraction"`
}

// RFQ is a request-for-quote for a Fixed Coupon Note (FCN) structured product.
//
// An FCN pays unconditional periodic coupons. At maturity the investor receives:
//   - Full principal, if the worst-of underlying performance is at or above the barrier.
//   - Worst-of performance × notional (cash settlement), if the barrier was breached.
//
// The optional KnockOut clause terminates the note early (autocall) if worst-of
// performance reaches the KO level on an observation date.
// The barrier is evaluated on a European basis (at maturity only).
type RFQ struct {
	RFQID                 string           `json:"rfq_id"`
	ProductType           string           `json:"product_type"`                      // must be "FCN"
	TradeDate             string           `json:"trade_date"`                        // YYYY-MM-DD valuation date
	Tenor                 string           `json:"tenor,omitempty"`                   // optional tenor from issue date, e.g. 12M, 1Y, 10D
	MaturityDate          string           `json:"maturity_date,omitempty"`           // optional if tenor is supplied; YYYY-MM-DD
	BusinessDayConvention string           `json:"business_day_convention,omitempty"` // following | modified_following | preceding | modified_preceding | unadjusted
	Notional              float64          `json:"notional"`                          // face value in Currency
	Currency              string           `json:"currency"`
	CouponRate            float64          `json:"coupon_rate"`      // annual rate, e.g. 0.10 = 10 %
	CouponFrequency       string           `json:"coupon_frequency"` // monthly | quarterly | semi-annual | annual
	BarrierLevel          float64          `json:"barrier_level"`    // knock-in barrier as fraction of initial, e.g. 0.75
	Strike                float64          `json:"strike"`           // reference level for loss calculation, typically 1.0
	Underlyings           []Underlying     `json:"underlyings"`
	Settlement            string           `json:"settlement"`                         // "cash" or "physical"
	IssueDateLagDays      int              `json:"issue_date_lag_days,omitempty"`      // business days from valuation date to issue date on the currency calendar
	SettlementLagDays     int              `json:"settlement_lag_days,omitempty"`      // business days from observation date to payment date on the currency calendar
	KnockOut              *KnockOutFeature `json:"knock_out,omitempty"`                // nil = no knock-out
	MarkupBps             float64          `json:"markup_bps"`                         // issuer markup in basis points (e.g. 50 = 0.50 %); applied to fair value
	TargetOfferedValuePct float64          `json:"target_offered_value_pct,omitempty"` // when > 0, solve for the coupon_rate that produces this offered price (% of notional)
}

// Greeks holds first-order price sensitivities.
type Greeks struct {
	// Delta is the dollar change in fair value for a $1 move in each underlying spot price.
	// Keys are the underlying tickers.
	Delta map[string]float64 `json:"delta"`
}

// PriceResult is the output returned by the FCN pricer.
type PriceResult struct {
	RFQID                 string             `json:"rfq_id"`
	ProductType           string             `json:"product_type"`
	ValuationDate         string             `json:"valuation_date"`
	IssueDate             string             `json:"issue_date"`
	MaturityDate          string             `json:"maturity_date"`
	Tenor                 string             `json:"tenor,omitempty"`
	BusinessDayConvention string             `json:"business_day_convention"`
	Notional              float64            `json:"notional"`
	Currency              string             `json:"currency"`
	Settlement            string             `json:"settlement"`
	IssueDateLagDays      int                `json:"issue_date_lag_days"`
	SettlementLagDays     int                `json:"settlement_lag_days"`
	FairValue             float64            `json:"fair_value"`                // mid present value in notional currency (before markup)
	FairValuePct          float64            `json:"fair_value_pct"`            // fair value as % of notional (before markup)
	MarkupBps             float64            `json:"markup_bps"`                // issuer markup applied
	MarkupAmount          float64            `json:"markup_amount"`             // markup in notional currency
	OfferedValue          float64            `json:"offered_value"`             // fair_value plus markup, in notional currency
	OfferedValuePct       float64            `json:"offered_value_pct"`         // offered_value as % of notional
	AnnualCouponRate      float64            `json:"annual_coupon_rate"`        // e.g. 0.10; equals the solved rate when target_offered_value_pct is set
	SolvedCouponRate      bool               `json:"solved_coupon_rate"`        // true when coupon_rate was solved from target_offered_value_pct
	BarrierLevel          float64            `json:"barrier_level"`             // e.g. 0.75
	TimeToMaturityYears   float64            `json:"time_to_maturity_years"`    // T from trade date to maturity
	Schedule              []ScheduleEntry    `json:"schedule"`                  // coupon/observation dates with payment dates and accrual fractions
	KnockOutLevel         float64            `json:"knock_out_level,omitempty"` // 0 if no KO
	Correlations          map[string]float64 `json:"correlations"`              // resolved pairwise correlations used in pricing, keyed "TICKER_A|TICKER_B"
	Greeks                Greeks             `json:"greeks"`
	NumSimulations        int                `json:"num_simulations"`
	PricingModel          string             `json:"pricing_model"`
	Status                string             `json:"status"`
	Error                 string             `json:"error,omitempty"`
}
