package main

import (
	"fmt"
	"strings"
	"time"
)

const (
	conventionFollowing          = "following"
	conventionModifiedFollowing  = "modified_following"
	conventionPreceding          = "preceding"
	conventionModifiedPreceding  = "modified_preceding"
	conventionUnadjusted         = "unadjusted"
	defaultBusinessDayConvention = conventionFollowing
)

type businessCalendar struct {
	name     string
	holidays map[string]struct{}
}

var (
	usdCurrencyCalendar = newBusinessCalendar("USD", buildUSDCurrencyHolidays(2023, 2036))
	usdExchangeCalendar = newBusinessCalendar("USD_EXCHANGE", buildUSDExchangeHolidays(2023, 2036))
)

func newBusinessCalendar(name string, holidays []time.Time) businessCalendar {
	holidaySet := make(map[string]struct{}, len(holidays))
	for _, holiday := range holidays {
		holidaySet[holiday.Format(dateLayout)] = struct{}{}
	}
	return businessCalendar{name: name, holidays: holidaySet}
}

func weekendOnlyCalendar(name string) businessCalendar {
	return businessCalendar{name: name, holidays: map[string]struct{}{}}
}

func (calendar businessCalendar) isBusinessDay(date time.Time) bool {
	if date.Weekday() == time.Saturday || date.Weekday() == time.Sunday {
		return false
	}
	_, isHoliday := calendar.holidays[date.Format(dateLayout)]
	return !isHoliday
}

func normalizeBusinessDayConvention(value string) (string, error) {
	if strings.TrimSpace(value) == "" {
		return defaultBusinessDayConvention, nil
	}
	replacer := strings.NewReplacer("-", "_", " ", "_")
	canonical := replacer.Replace(strings.ToLower(strings.TrimSpace(value)))
	switch canonical {
	case conventionFollowing, "f":
		return conventionFollowing, nil
	case conventionModifiedFollowing, "mf", "mod_following", "modifiedfollowing":
		return conventionModifiedFollowing, nil
	case conventionPreceding, "p":
		return conventionPreceding, nil
	case conventionModifiedPreceding, "mp", "mod_preceding", "modifiedpreceding":
		return conventionModifiedPreceding, nil
	case conventionUnadjusted, "u":
		return conventionUnadjusted, nil
	default:
		return "", fmt.Errorf("unsupported business_day_convention %q", value)
	}
}

func resolveCalendars(currency string) (businessCalendar, businessCalendar) {
	switch strings.ToUpper(strings.TrimSpace(currency)) {
	case "", "USD":
		return usdCurrencyCalendar, usdExchangeCalendar
	default:
		name := strings.ToUpper(strings.TrimSpace(currency))
		return weekendOnlyCalendar(name), weekendOnlyCalendar(name+"_EXCHANGE")
	}
}

func addBusinessDays(date time.Time, days int, calendar businessCalendar) time.Time {
	current := date
	for remaining := days; remaining > 0; {
		current = current.AddDate(0, 0, 1)
		if !calendar.isBusinessDay(current) {
			continue
		}
		remaining--
	}
	return current
}

func adjustDate(date time.Time, convention string, calendar businessCalendar) time.Time {
	if convention == conventionUnadjusted || calendar.isBusinessDay(date) {
		return date
	}

	move := func(step int) time.Time {
		adjusted := date
		for {
			adjusted = adjusted.AddDate(0, 0, step)
			if calendar.isBusinessDay(adjusted) {
				return adjusted
			}
		}
	}

	switch convention {
	case conventionFollowing:
		return move(1)
	case conventionModifiedFollowing:
		following := move(1)
		if following.Month() != date.Month() {
			return adjustDate(date, conventionPreceding, calendar)
		}
		return following
	case conventionPreceding:
		return move(-1)
	case conventionModifiedPreceding:
		preceding := move(-1)
		if preceding.Month() != date.Month() {
			return adjustDate(date, conventionFollowing, calendar)
		}
		return preceding
	default:
		return date
	}
}

func addTenorDate(date time.Time, years, months, days int) time.Time {
	totalMonths := years*12 + months
	adjusted := addMonthsClamped(date, totalMonths)
	if days != 0 {
		adjusted = adjusted.AddDate(0, 0, days)
	}
	return adjusted
}

func addMonthsClamped(date time.Time, months int) time.Time {
	if months == 0 {
		return date
	}
	totalMonths := int(date.Month()) - 1 + months
	year := date.Year() + totalMonths/12
	monthIndex := totalMonths % 12
	if monthIndex < 0 {
		monthIndex += 12
		year--
	}
	month := time.Month(monthIndex + 1)
	day := date.Day()
	lastDay := daysInMonth(year, month)
	if day > lastDay {
		day = lastDay
	}
	return time.Date(year, month, day, date.Hour(), date.Minute(), date.Second(), date.Nanosecond(), date.Location())
}

func daysInMonth(year int, month time.Month) int {
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

func buildUSDCurrencyHolidays(startYear, endYear int) []time.Time {
	holidays := make([]time.Time, 0, (endYear-startYear+1)*10)
	for year := startYear; year <= endYear; year++ {
		holidays = append(holidays,
			observedFixedHoliday(year, time.January, 1),
			nthWeekdayOfMonth(year, time.January, time.Monday, 3),
			nthWeekdayOfMonth(year, time.February, time.Monday, 3),
			lastWeekdayOfMonth(year, time.May, time.Monday),
			observedFixedHoliday(year, time.June, 19),
			observedFixedHoliday(year, time.July, 4),
			nthWeekdayOfMonth(year, time.September, time.Monday, 1),
			nthWeekdayOfMonth(year, time.October, time.Monday, 2),
			observedFixedHoliday(year, time.November, 11),
			nthWeekdayOfMonth(year, time.November, time.Thursday, 4),
			observedFixedHoliday(year, time.December, 25),
		)
	}
	return holidays
}

func buildUSDExchangeHolidays(startYear, endYear int) []time.Time {
	holidays := make([]time.Time, 0, (endYear-startYear+1)*9)
	for year := startYear; year <= endYear; year++ {
		easter := easterSunday(year)
		holidays = append(holidays,
			observedFixedHoliday(year, time.January, 1),
			nthWeekdayOfMonth(year, time.January, time.Monday, 3),
			nthWeekdayOfMonth(year, time.February, time.Monday, 3),
			easter.AddDate(0, 0, -2),
			lastWeekdayOfMonth(year, time.May, time.Monday),
			observedFixedHoliday(year, time.June, 19),
			observedFixedHoliday(year, time.July, 4),
			nthWeekdayOfMonth(year, time.September, time.Monday, 1),
			nthWeekdayOfMonth(year, time.November, time.Thursday, 4),
			observedFixedHoliday(year, time.December, 25),
		)
	}
	return holidays
}

func observedFixedHoliday(year int, month time.Month, day int) time.Time {
	holiday := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	switch holiday.Weekday() {
	case time.Saturday:
		return holiday.AddDate(0, 0, -1)
	case time.Sunday:
		return holiday.AddDate(0, 0, 1)
	default:
		return holiday
	}
}

func nthWeekdayOfMonth(year int, month time.Month, weekday time.Weekday, occurrence int) time.Time {
	date := time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
	offset := (int(weekday) - int(date.Weekday()) + 7) % 7
	return date.AddDate(0, 0, offset+7*(occurrence-1))
}

func lastWeekdayOfMonth(year int, month time.Month, weekday time.Weekday) time.Time {
	date := time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC)
	offset := (int(date.Weekday()) - int(weekday) + 7) % 7
	return date.AddDate(0, 0, -offset)
}

func easterSunday(year int) time.Time {
	a := year % 19
	b := year / 100
	c := year % 100
	d := b / 4
	e := b % 4
	f := (b + 8) / 25
	g := (b - f + 1) / 3
	h := (19*a + b - d - g + 15) % 30
	i := c / 4
	k := c % 4
	l := (32 + 2*e + 2*i - h - k) % 7
	m := (a + 11*h + 22*l) / 451
	month := (h + l - 7*m + 114) / 31
	day := ((h + l - 7*m + 114) % 31) + 1
	return time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
}