package main

import (
	"fmt"
	"math"
	"math/rand"
	"strconv"
	"strings"
	"time"
)

const (
	defaultNumSims = 100_000
	pricingSeed    = int64(42)
	bumpPct        = 0.01
	dayCountBasis  = 365.25
)

type scheduleEvent struct {
	observationDate time.Time
	paymentDate     time.Time
	observationTime float64
	paymentTime     float64
	accrualFraction float64
}

type resolvedRFQ struct {
	RFQ
	valuationDate  time.Time
	issueDate      time.Time
	maturityAnchor time.Time
	maturityDate   time.Time
	schedule       []scheduleEvent
	koObservation  []bool
}

type tenorSpec struct {
	years     int
	months    int
	days      int
	canonical string
}

func normalizeFrequency(value string) (string, int, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "monthly":
		return "monthly", 1, nil
	case "quarterly":
		return "quarterly", 3, nil
	case "semi-annual", "semiannual":
		return "semi-annual", 6, nil
	case "annual", "yearly":
		return "annual", 12, nil
	default:
		return "", 0, fmt.Errorf("unsupported frequency %q", value)
	}
}

func normalizeSettlement(value string) (string, error) {
	if strings.TrimSpace(value) == "" {
		return "cash", nil
	}
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "cash", "physical":
		return strings.ToLower(strings.TrimSpace(value)), nil
	default:
		return "", fmt.Errorf("unsupported settlement %q", value)
	}
}

func parseDate(field, value string) (time.Time, error) {
	t, err := time.Parse(dateLayout, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid %s %q: %w", field, value, err)
	}
	return t, nil
}

func parseTenor(value string) (tenorSpec, error) {
	raw := strings.TrimSpace(value)
	if raw == "" {
		return tenorSpec{}, fmt.Errorf("tenor must not be empty")
	}
	upper := strings.ToUpper(raw)
	if len(upper) < 2 {
		return tenorSpec{}, fmt.Errorf("unsupported tenor %q", value)
	}
	unit := upper[len(upper)-1]
	number, err := strconv.Atoi(strings.TrimSpace(upper[:len(upper)-1]))
	if err != nil || number <= 0 {
		return tenorSpec{}, fmt.Errorf("unsupported tenor %q", value)
	}

	spec := tenorSpec{canonical: fmt.Sprintf("%d%c", number, unit)}
	switch unit {
	case 'D':
		spec.days = number
	case 'W':
		spec.days = 7 * number
	case 'M':
		spec.months = number
	case 'Y':
		spec.years = number
	default:
		return tenorSpec{}, fmt.Errorf("unsupported tenor %q", value)
	}
	return spec, nil
}

func yearFraction(start, end time.Time) float64 {
	return end.Sub(start).Hours() / (24.0 * dayCountBasis)
}

func sameDate(a, b time.Time) bool {
	return a.Year() == b.Year() && a.Month() == b.Month() && a.Day() == b.Day()
}

func buildObservationDates(issueDate, maturityAnchor, maturityDate time.Time, frequency, businessDayConvention string, exchangeCalendar businessCalendar) ([]time.Time, error) {
	_, monthsPerPeriod, err := normalizeFrequency(frequency)
	if err != nil {
		return nil, err
	}

	seen := make(map[string]struct{})
	var dates []time.Time
	for stepMonths := monthsPerPeriod; ; stepMonths += monthsPerPeriod {
		unadjusted := addMonthsClamped(issueDate, stepMonths)
		if unadjusted.After(maturityAnchor) {
			break
		}
		adjusted := adjustDate(unadjusted, businessDayConvention, exchangeCalendar)
		key := adjusted.Format(dateLayout)
		if _, exists := seen[key]; !exists {
			seen[key] = struct{}{}
			dates = append(dates, adjusted)
		}
	}
	if len(dates) == 0 || !sameDate(dates[len(dates)-1], maturityDate) {
		dates = append(dates, maturityDate)
	} else {
		dates[len(dates)-1] = maturityDate
	}
	return dates, nil
}

func buildSchedule(valuationDate, issueDate, maturityAnchor, maturityDate time.Time, frequency, businessDayConvention string, currencyCalendar, exchangeCalendar businessCalendar, settlementLagDays int) ([]scheduleEvent, error) {
	observationDates, err := buildObservationDates(issueDate, maturityAnchor, maturityDate, frequency, businessDayConvention, exchangeCalendar)
	if err != nil {
		return nil, err
	}

	schedule := make([]scheduleEvent, len(observationDates))
	accrualStart := issueDate
	for i, observationDate := range observationDates {
		paymentDate := addBusinessDays(observationDate, settlementLagDays, currencyCalendar)
		paymentDate = adjustDate(paymentDate, businessDayConvention, currencyCalendar)
		schedule[i] = scheduleEvent{
			observationDate: observationDate,
			paymentDate:     paymentDate,
			observationTime: yearFraction(valuationDate, observationDate),
			paymentTime:     yearFraction(valuationDate, paymentDate),
			accrualFraction: yearFraction(accrualStart, observationDate),
		}
		accrualStart = observationDate
	}
	return schedule, nil
}

func buildKOObservationSet(schedule []scheduleEvent, issueDate, maturityAnchor, maturityDate time.Time, couponFrequency, businessDayConvention string, exchangeCalendar businessCalendar, ko *KnockOutFeature) ([]bool, error) {
	result := make([]bool, len(schedule))
	if ko == nil {
		return result, nil
	}
	if ko.ObservationFrequency == "" || ko.ObservationFrequency == couponFrequency {
		for i := range result {
			result[i] = true
		}
		return result, nil
	}

	koDates, err := buildObservationDates(issueDate, maturityAnchor, maturityDate, ko.ObservationFrequency, businessDayConvention, exchangeCalendar)
	if err != nil {
		return nil, err
	}
	allowed := make(map[string]struct{}, len(koDates))
	for _, observationDate := range koDates {
		allowed[observationDate.Format(dateLayout)] = struct{}{}
	}
	for i, event := range schedule {
		_, result[i] = allowed[event.observationDate.Format(dateLayout)]
	}
	return result, nil
}

func resolveRFQ(rfq RFQ) (resolvedRFQ, error) {
	if len(rfq.Underlyings) == 0 {
		return resolvedRFQ{}, fmt.Errorf("at least one underlying is required")
	}
	if rfq.Notional <= 0 {
		return resolvedRFQ{}, fmt.Errorf("notional must be positive, got %g", rfq.Notional)
	}
	if rfq.CouponRate < 0 {
		return resolvedRFQ{}, fmt.Errorf("coupon_rate must be non-negative, got %g", rfq.CouponRate)
	}
	if rfq.TargetOfferedValuePct < 0 {
		return resolvedRFQ{}, fmt.Errorf("target_offered_value_pct must be non-negative, got %g", rfq.TargetOfferedValuePct)
	}
	if rfq.BarrierLevel <= 0 || rfq.BarrierLevel >= 1 {
		return resolvedRFQ{}, fmt.Errorf("barrier_level must be in (0, 1), got %g", rfq.BarrierLevel)
	}
	if rfq.Strike <= 0 {
		return resolvedRFQ{}, fmt.Errorf("strike must be positive, got %g", rfq.Strike)
	}
	if rfq.IssueDateLagDays < 0 {
		return resolvedRFQ{}, fmt.Errorf("issue_date_lag_days must be non-negative, got %d", rfq.IssueDateLagDays)
	}
	if rfq.SettlementLagDays < 0 {
		return resolvedRFQ{}, fmt.Errorf("settlement_lag_days must be non-negative, got %d", rfq.SettlementLagDays)
	}
	for _, u := range rfq.Underlyings {
		if u.InitialPrice <= 0 {
			return resolvedRFQ{}, fmt.Errorf("initial_price for %q must be positive", u.Ticker)
		}
		if u.CurrentPrice <= 0 {
			return resolvedRFQ{}, fmt.Errorf("current_price for %q must be positive", u.Ticker)
		}
	}

	valuationDate, err := parseDate("trade_date", rfq.TradeDate)
	if err != nil {
		return resolvedRFQ{}, err
	}
	businessDayConvention, err := normalizeBusinessDayConvention(rfq.BusinessDayConvention)
	if err != nil {
		return resolvedRFQ{}, err
	}
	currencyCalendar, exchangeCalendar := resolveCalendars(rfq.Currency)
	issueDate := addBusinessDays(valuationDate, rfq.IssueDateLagDays, currencyCalendar)
	issueDate = adjustDate(issueDate, businessDayConvention, currencyCalendar)

	settlement, err := normalizeSettlement(rfq.Settlement)
	if err != nil {
		return resolvedRFQ{}, err
	}
	frequency, _, err := normalizeFrequency(rfq.CouponFrequency)
	if err != nil {
		return resolvedRFQ{}, fmt.Errorf("coupon_frequency: %w", err)
	}

	normalized := rfq
	normalized.BusinessDayConvention = businessDayConvention
	normalized.CouponFrequency = frequency
	normalized.Settlement = settlement

	if normalized.KnockOut != nil {
		if normalized.KnockOut.Level <= 0 {
			return resolvedRFQ{}, fmt.Errorf("knock_out.level must be positive, got %g", normalized.KnockOut.Level)
		}
		ko := *normalized.KnockOut
		if strings.TrimSpace(ko.ObservationFrequency) == "" {
			ko.ObservationFrequency = frequency
		} else {
			canonicalFreq, _, err := normalizeFrequency(ko.ObservationFrequency)
			if err != nil {
				return resolvedRFQ{}, fmt.Errorf("knock_out.observation_frequency: %w", err)
			}
			ko.ObservationFrequency = canonicalFreq
		}
		normalized.KnockOut = &ko
	}

	tenorValue := strings.TrimSpace(normalized.Tenor)
	maturityValue := strings.TrimSpace(normalized.MaturityDate)
	if tenorValue == "" && maturityValue == "" {
		return resolvedRFQ{}, fmt.Errorf("either tenor or maturity_date is required")
	}

	var maturityAnchor time.Time
	var maturityDate time.Time
	if tenorValue != "" {
		spec, err := parseTenor(tenorValue)
		if err != nil {
			return resolvedRFQ{}, err
		}
		maturityAnchor = addTenorDate(issueDate, spec.years, spec.months, spec.days)
		maturityDate = adjustDate(maturityAnchor, businessDayConvention, exchangeCalendar)
		normalized.Tenor = spec.canonical
	}
	if maturityValue != "" {
		explicitMaturity, err := parseDate("maturity_date", maturityValue)
		if err != nil {
			return resolvedRFQ{}, err
		}
		explicitAdjusted := adjustDate(explicitMaturity, businessDayConvention, exchangeCalendar)
		if !maturityDate.IsZero() && !sameDate(maturityDate, explicitAdjusted) {
			return resolvedRFQ{}, fmt.Errorf("maturity_date %q does not match tenor %q from issue date %q", maturityValue, normalized.Tenor, issueDate.Format(dateLayout))
		}
		maturityAnchor = explicitMaturity
		maturityDate = explicitAdjusted
	}
	if !maturityDate.After(issueDate) {
		return resolvedRFQ{}, fmt.Errorf("maturity_date must be after issue date")
	}
	normalized.MaturityDate = maturityDate.Format(dateLayout)

	schedule, err := buildSchedule(valuationDate, issueDate, maturityAnchor, maturityDate, normalized.CouponFrequency, businessDayConvention, currencyCalendar, exchangeCalendar, normalized.SettlementLagDays)
	if err != nil {
		return resolvedRFQ{}, err
	}
	koObservation, err := buildKOObservationSet(schedule, issueDate, maturityAnchor, maturityDate, normalized.CouponFrequency, businessDayConvention, exchangeCalendar, normalized.KnockOut)
	if err != nil {
		return resolvedRFQ{}, err
	}

	return resolvedRFQ{
		RFQ:            normalized,
		valuationDate:  valuationDate,
		issueDate:      issueDate,
		maturityAnchor: maturityAnchor,
		maturityDate:   maturityDate,
		schedule:       schedule,
		koObservation:  koObservation,
	}, nil
}

func cholesky(A [][]float64) [][]float64 {
	n := len(A)
	L := make([][]float64, n)
	for i := range L {
		L[i] = make([]float64, n)
	}
	for i := range n {
		for j := 0; j <= i; j++ {
			s := A[i][j]
			for k := 0; k < j; k++ {
				s -= L[i][k] * L[j][k]
			}
			if i == j {
				if s < 1e-15 {
					s = 1e-15
				}
				L[i][j] = math.Sqrt(s)
			} else {
				if math.Abs(L[j][j]) < 1e-15 {
					L[i][j] = 0
				} else {
					L[i][j] = s / L[j][j]
				}
			}
		}
	}
	return L
}

func simulateStep(prices, zBuf, yBuf []float64, L [][]float64, md MarketData, dt float64, rng *rand.Rand) {
	if dt <= 0 {
		return
	}
	sqrtDt := math.Sqrt(dt)
	for k := range zBuf {
		zBuf[k] = rng.NormFloat64()
	}
	for i := range prices {
		yBuf[i] = 0
		for j := 0; j <= i; j++ {
			yBuf[i] += L[i][j] * zBuf[j]
		}
	}
	for i := range prices {
		drift := (md.RiskFreeRate - md.DividendYields[i] - 0.5*md.Volatilities[i]*md.Volatilities[i]) * dt
		prices[i] *= math.Exp(drift + md.Volatilities[i]*yBuf[i]*sqrtDt)
	}
}

func worstUnderlying(prices []float64) (int, float64) {
	worstIndex := 0
	worstOf := prices[0]
	for i, p := range prices[1:] {
		if p < worstOf {
			worstIndex = i + 1
			worstOf = p
		}
	}
	return worstIndex, worstOf
}

func simulateFCN(resolved resolvedRFQ, md MarketData, numSims int, rng *rand.Rand) float64 {
	n := len(resolved.Underlyings)
	L := cholesky(md.Correlations)

	initRatios := make([]float64, n)
	for i, u := range resolved.Underlyings {
		initRatios[i] = u.CurrentPrice / u.InitialPrice
	}

	zBuf := make([]float64, n)
	yBuf := make([]float64, n)
	prices := make([]float64, n)
	totalPV := 0.0

	for range numSims {
		copy(prices, initRatios)
		prevObservationTime := 0.0
		payoff := 0.0
		knockedOut := false

		for idx, event := range resolved.schedule {
			simulateStep(prices, zBuf, yBuf, L, md, event.observationTime-prevObservationTime, rng)

			couponAmount := resolved.CouponRate * event.accrualFraction * resolved.Notional
			paymentDF := math.Exp(-md.RiskFreeRate * event.paymentTime)

			if resolved.KnockOut != nil && resolved.koObservation[idx] {
				_, worstOf := worstUnderlying(prices)
				if worstOf >= resolved.KnockOut.Level {
					payoff += couponAmount * paymentDF
					payoff += resolved.Notional * paymentDF
					knockedOut = true
					break
				}
			}

			payoff += couponAmount * paymentDF
			prevObservationTime = event.observationTime
		}

		if !knockedOut {
			finalEvent := resolved.schedule[len(resolved.schedule)-1]
			worstIndex, worstOf := worstUnderlying(prices)

			switch {
			case worstOf >= resolved.BarrierLevel:
				payoff += resolved.Notional * math.Exp(-md.RiskFreeRate*finalEvent.paymentTime)
			case resolved.Settlement == "cash":
				payoff += resolved.Notional * worstOf / resolved.Strike * math.Exp(-md.RiskFreeRate*finalEvent.paymentTime)
			default:
				dtToPayment := finalEvent.paymentTime - finalEvent.observationTime
				simulateStep(prices, zBuf, yBuf, L, md, dtToPayment, rng)
				deliveredUnits := resolved.Notional / (resolved.Strike * resolved.Underlyings[worstIndex].InitialPrice)
				deliveredSpot := resolved.Underlyings[worstIndex].InitialPrice * prices[worstIndex]
				payoff += deliveredUnits * deliveredSpot * math.Exp(-md.RiskFreeRate*finalEvent.paymentTime)
			}
		}

		totalPV += payoff
	}

	return totalPV / float64(numSims)
}

func solveCouponRate(resolved resolvedRFQ, md MarketData, targetOffered float64) (float64, error) {
	const (
		maxIter  = 60
		tol      = 1.0
		couponLo = 0.0
		couponHi = 5.0
	)
	markupAmount := resolved.MarkupBps / 10000 * resolved.Notional
	targetMid := targetOffered - markupAmount

	eval := func(rate float64) float64 {
		trial := resolved
		trial.CouponRate = rate
		return simulateFCN(trial, md, defaultNumSims, rand.New(rand.NewSource(pricingSeed)))
	}

	lo, hi := couponLo, couponHi
	fLo := eval(lo) - targetMid
	fHi := eval(hi) - targetMid

	if fLo > 0 {
		return 0, fmt.Errorf("target mid price (%.2f) is below the zero-coupon value (%.2f); no solution", targetMid, eval(lo))
	}
	if fHi < 0 {
		return 0, fmt.Errorf("target mid price (%.2f) exceeds max-coupon value (%.2f); no solution", targetMid, eval(hi))
	}

	for range maxIter {
		mid := (lo + hi) / 2
		fMid := eval(mid) - targetMid
		if math.Abs(fMid) < tol {
			return mid, nil
		}
		if fMid < 0 {
			lo = mid
		} else {
			hi = mid
		}
	}
	return (lo + hi) / 2, nil
}

func roundTo(value float64, places int) float64 {
	scale := math.Pow(10, float64(places))
	return math.Round(value*scale) / scale
}

func buildResultSchedule(schedule []scheduleEvent) []ScheduleEntry {
	result := make([]ScheduleEntry, len(schedule))
	for i, event := range schedule {
		result[i] = ScheduleEntry{
			ObservationDate: event.observationDate.Format(dateLayout),
			PaymentDate:     event.paymentDate.Format(dateLayout),
			AccrualFraction: roundTo(event.accrualFraction, 8),
		}
	}
	return result
}

func PriceFCN(rfq RFQ, md MarketData) PriceResult {
	resolved, err := resolveRFQ(rfq)
	if err != nil {
		return PriceResult{
			RFQID:  rfq.RFQID,
			Status: "ERROR",
			Error:  err.Error(),
		}
	}

	solvedCoupon := false
	if resolved.TargetOfferedValuePct > 0 {
		targetOffered := resolved.TargetOfferedValuePct / 100 * resolved.Notional
		solved, err := solveCouponRate(resolved, md, targetOffered)
		if err != nil {
			return PriceResult{RFQID: resolved.RFQID, Status: "ERROR", Error: err.Error()}
		}
		resolved.CouponRate = solved
		solvedCoupon = true
	}

	basePV := simulateFCN(resolved, md, defaultNumSims, rand.New(rand.NewSource(pricingSeed)))

	n := len(resolved.Underlyings)
	deltaMap := make(map[string]float64, n)
	for i := 0; i < n; i++ {
		bump := resolved.Underlyings[i].CurrentPrice * bumpPct

		upResolved := resolved
		upUnderlyings := make([]Underlying, n)
		copy(upUnderlyings, resolved.Underlyings)
		upUnderlyings[i].CurrentPrice += bump
		upResolved.Underlyings = upUnderlyings

		downResolved := resolved
		downUnderlyings := make([]Underlying, n)
		copy(downUnderlyings, resolved.Underlyings)
		downUnderlyings[i].CurrentPrice -= bump
		downResolved.Underlyings = downUnderlyings

		pvUp := simulateFCN(upResolved, md, defaultNumSims, rand.New(rand.NewSource(pricingSeed)))
		pvDn := simulateFCN(downResolved, md, defaultNumSims, rand.New(rand.NewSource(pricingSeed)))

		deltaMap[resolved.Underlyings[i].Ticker] = (pvUp - pvDn) / (2 * bump)
	}

	pricingModel := "Monte Carlo - correlated GBM, European worst-of barrier, ACT/365.25 accrual"
	if resolved.KnockOut != nil {
		pricingModel += ", autocall knock-out"
	}
	if resolved.Settlement == "physical" {
		pricingModel += ", physical settlement below barrier"
	} else {
		pricingModel += ", cash settlement"
	}

	markupAmount := roundTo(resolved.MarkupBps/10000*resolved.Notional, 2)
	offeredPV := basePV + markupAmount

	var knockOutLevel float64
	if resolved.KnockOut != nil {
		knockOutLevel = resolved.KnockOut.Level
	}

	corrMap := make(map[string]float64)
	for i := range n {
		for j := i + 1; j < n; j++ {
			key := resolved.Underlyings[i].Ticker + "|" + resolved.Underlyings[j].Ticker
			corrMap[key] = roundTo(md.Correlations[i][j], 4)
		}
	}

	return PriceResult{
		RFQID:                 resolved.RFQID,
		ProductType:           resolved.ProductType,
		ValuationDate:         resolved.valuationDate.Format(dateLayout),
		IssueDate:             resolved.issueDate.Format(dateLayout),
		MaturityDate:          resolved.maturityDate.Format(dateLayout),
		Tenor:                 resolved.Tenor,
		BusinessDayConvention: resolved.BusinessDayConvention,
		Notional:              resolved.Notional,
		Currency:              resolved.Currency,
		Settlement:            resolved.Settlement,
		IssueDateLagDays:      resolved.IssueDateLagDays,
		SettlementLagDays:     resolved.SettlementLagDays,
		FairValue:             roundTo(basePV, 2),
		FairValuePct:          roundTo(basePV/resolved.Notional*100, 2),
		MarkupBps:             resolved.MarkupBps,
		MarkupAmount:          markupAmount,
		OfferedValue:          roundTo(offeredPV, 2),
		OfferedValuePct:       roundTo(offeredPV/resolved.Notional*100, 2),
		AnnualCouponRate:      roundTo(resolved.CouponRate, 7),
		SolvedCouponRate:      solvedCoupon,
		BarrierLevel:          resolved.BarrierLevel,
		TimeToMaturityYears:   roundTo(yearFraction(resolved.valuationDate, resolved.maturityDate), 3),
		Schedule:              buildResultSchedule(resolved.schedule),
		KnockOutLevel:         knockOutLevel,
		Correlations:          corrMap,
		Greeks: Greeks{
			Delta: deltaMap,
		},
		NumSimulations: defaultNumSims,
		PricingModel:   pricingModel,
		Status:         "OK",
	}
}
