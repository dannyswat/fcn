package main

import (
	"math"
	"math/rand"
	"testing"
)

func flatMarketData(n int, rate, vol, dividend float64) MarketData {
	vols := make([]float64, n)
	divs := make([]float64, n)
	corr := make([][]float64, n)
	for i := 0; i < n; i++ {
		vols[i] = vol
		divs[i] = dividend
		corr[i] = make([]float64, n)
		for j := 0; j < n; j++ {
			if i == j {
				corr[i][j] = 1
			}
		}
	}
	return MarketData{
		RiskFreeRate:   rate,
		Volatilities:   vols,
		Correlations:   corr,
		DividendYields: divs,
	}
}

func baseRFQ() RFQ {
	return RFQ{
		RFQID:           "TEST",
		ProductType:     "FCN",
		TradeDate:       "2026-05-07",
		Tenor:           "1Y",
		Notional:        1000000,
		Currency:        "USD",
		CouponRate:      0.10,
		CouponFrequency: "quarterly",
		BarrierLevel:    0.75,
		Strike:          1.0,
		Settlement:      "cash",
		Underlyings: []Underlying{{
			Ticker:       "AAPL",
			InitialPrice: 100,
			CurrentPrice: 100,
		}},
	}
}

func TestResolveRFQRejectsInvalidFrequency(t *testing.T) {
	rfq := baseRFQ()
	rfq.CouponFrequency = "montly"

	_, err := resolveRFQ(rfq)
	if err == nil || err.Error() != `coupon_frequency: unsupported frequency "montly"` {
		t.Fatalf("expected invalid frequency error, got %v", err)
	}
}

func TestResolveRFQBuildsScheduleFromTenorAndLags(t *testing.T) {
	rfq := baseRFQ()
	rfq.CouponFrequency = "monthly"
	rfq.IssueDateLagDays = 2
	rfq.SettlementLagDays = 2

	resolved, err := resolveRFQ(rfq)
	if err != nil {
		t.Fatalf("resolveRFQ returned error: %v", err)
	}
	if got, want := resolved.issueDate.Format(dateLayout), "2026-05-11"; got != want {
		t.Fatalf("issue date = %s, want %s", got, want)
	}
	if got, want := resolved.maturityDate.Format(dateLayout), "2027-05-11"; got != want {
		t.Fatalf("maturity date = %s, want %s", got, want)
	}
	if got, want := len(resolved.schedule), 12; got != want {
		t.Fatalf("schedule length = %d, want %d", got, want)
	}
	if got, want := resolved.schedule[0].observationDate.Format(dateLayout), "2026-06-11"; got != want {
		t.Fatalf("first observation = %s, want %s", got, want)
	}
	if got, want := resolved.schedule[0].paymentDate.Format(dateLayout), "2026-06-15"; got != want {
		t.Fatalf("first payment = %s, want %s", got, want)
	}
	if got, want := resolved.schedule[len(resolved.schedule)-1].paymentDate.Format(dateLayout), "2027-05-13"; got != want {
		t.Fatalf("final payment = %s, want %s", got, want)
	}
}

func TestResolveRFQAppliesUSDCurrencyHolidayToIssueDate(t *testing.T) {
	rfq := baseRFQ()
	rfq.TradeDate = "2026-07-02"
	rfq.Tenor = "1M"
	rfq.CouponFrequency = "monthly"
	rfq.IssueDateLagDays = 1

	resolved, err := resolveRFQ(rfq)
	if err != nil {
		t.Fatalf("resolveRFQ returned error: %v", err)
	}
	if got, want := resolved.issueDate.Format(dateLayout), "2026-07-06"; got != want {
		t.Fatalf("issue date = %s, want %s", got, want)
	}
}

func TestResolveRFQSeparatesExchangeAndCurrencyCalendars(t *testing.T) {
	rfq := baseRFQ()
	rfq.TradeDate = "2026-09-14"
	rfq.Tenor = ""
	rfq.MaturityDate = "2026-10-12"
	rfq.CouponFrequency = "monthly"
	rfq.SettlementLagDays = 0

	resolved, err := resolveRFQ(rfq)
	if err != nil {
		t.Fatalf("resolveRFQ returned error: %v", err)
	}
	if got, want := resolved.schedule[0].observationDate.Format(dateLayout), "2026-10-12"; got != want {
		t.Fatalf("observation date = %s, want %s", got, want)
	}
	if got, want := resolved.schedule[0].paymentDate.Format(dateLayout), "2026-10-13"; got != want {
		t.Fatalf("payment date = %s, want %s", got, want)
	}
}

func TestResolveRFQUsesModifiedFollowingAtMonthEnd(t *testing.T) {
	rfq := baseRFQ()
	rfq.TradeDate = "2026-01-30"
	rfq.Tenor = "1M"
	rfq.CouponFrequency = "monthly"
	rfq.BusinessDayConvention = "modified_following"

	resolved, err := resolveRFQ(rfq)
	if err != nil {
		t.Fatalf("resolveRFQ returned error: %v", err)
	}
	if got, want := resolved.maturityDate.Format(dateLayout), "2026-02-27"; got != want {
		t.Fatalf("maturity date = %s, want %s", got, want)
	}
	if got, want := resolved.schedule[0].observationDate.Format(dateLayout), "2026-02-27"; got != want {
		t.Fatalf("observation date = %s, want %s", got, want)
	}
}

func TestPriceFCNOfferedValueAddsMarkup(t *testing.T) {
	rfq := baseRFQ()
	rfq.MarkupBps = 50
	md := flatMarketData(len(rfq.Underlyings), 0.0, 0.0, 0.0)

	result := PriceFCN(rfq, md)
	if result.Status != "OK" {
		t.Fatalf("PriceFCN status = %s, error = %s", result.Status, result.Error)
	}
	if diff := math.Abs((result.OfferedValue - result.FairValue) - result.MarkupAmount); diff > 0.01 {
		t.Fatalf("offered value difference = %v, want markup amount %v", result.OfferedValue-result.FairValue, result.MarkupAmount)
	}
	if got, want := result.BusinessDayConvention, conventionFollowing; got != want {
		t.Fatalf("business day convention = %s, want %s", got, want)
	}
	if got, want := result.OfferedValuePct, roundTo(result.OfferedValue/rfq.Notional*100, 2); got != want {
		t.Fatalf("offered value pct = %v, want %v", got, want)
	}
}

func TestPhysicalSettlementUsesSettlementLagExposure(t *testing.T) {
	md := flatMarketData(1, 0.05, 0.0, 0.0)

	cashRFQ := baseRFQ()
	cashRFQ.Tenor = "10D"
	cashRFQ.CouponRate = 0
	cashRFQ.CouponFrequency = "annual"
	cashRFQ.BarrierLevel = 0.90
	cashRFQ.SettlementLagDays = 5
	cashRFQ.Underlyings[0].InitialPrice = 100
	cashRFQ.Underlyings[0].CurrentPrice = 50

	physicalRFQ := cashRFQ
	physicalRFQ.Settlement = "physical"

	resolvedCash, err := resolveRFQ(cashRFQ)
	if err != nil {
		t.Fatalf("resolveRFQ cash returned error: %v", err)
	}
	resolvedPhysical, err := resolveRFQ(physicalRFQ)
	if err != nil {
		t.Fatalf("resolveRFQ physical returned error: %v", err)
	}

	cashPV := simulateFCN(resolvedCash, md, 1, rand.New(rand.NewSource(1)))
	physicalPV := simulateFCN(resolvedPhysical, md, 1, rand.New(rand.NewSource(1)))
	if !(physicalPV > cashPV) {
		t.Fatalf("expected physical PV %v to exceed cash PV %v", physicalPV, cashPV)
	}

	finalEvent := resolvedCash.schedule[len(resolvedCash.schedule)-1]
	lag := finalEvent.paymentTime - finalEvent.observationTime
	expectedCash := 0.5 * cashRFQ.Notional * math.Exp(-md.RiskFreeRate*lag)
	if math.Abs(cashPV-expectedCash) > 1e-6*cashRFQ.Notional {
		t.Fatalf("cash PV = %v, want %v", cashPV, expectedCash)
	}
}
