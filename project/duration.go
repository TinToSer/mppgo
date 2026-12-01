// Authored By: TinToSer (github.com/tintoser)
// Developed by: Claude Sonnet

package project

// TimeUnit is the unit a Duration is expressed in, mirroring MPXJ's TimeUnit.
type TimeUnit int

const (
	Minutes TimeUnit = iota
	Hours
	Days
	Weeks
	Months
	Years
	Percent
	ElapsedMinutes
	ElapsedHours
	ElapsedDays
	ElapsedWeeks
	ElapsedMonths
	ElapsedYears
	ElapsedPercent
)

// String returns the short name MS Project uses for the unit ("d", "h",
// "ed", ...), with elapsed units carrying the "e" prefix.
func (u TimeUnit) String() string {
	switch u {
	case Minutes:
		return "m"
	case Hours:
		return "h"
	case Days:
		return "d"
	case Weeks:
		return "w"
	case Months:
		return "mo"
	case Years:
		return "y"
	case Percent:
		return "%"
	case ElapsedMinutes:
		return "em"
	case ElapsedHours:
		return "eh"
	case ElapsedDays:
		return "ed"
	case ElapsedWeeks:
		return "ew"
	case ElapsedMonths:
		return "emo"
	case ElapsedYears:
		return "ey"
	case ElapsedPercent:
		return "e%"
	default:
		return "?"
	}
}

// Duration is an amount of work/time expressed in a particular TimeUnit.
type Duration struct {
	Amount float64
	Units  TimeUnit
}

// Default MS Project duration conversion factors used when Properties does
// not specify them (or is nil).
const (
	defaultMinutesPerDay  = 8 * 60
	defaultMinutesPerWeek = 5 * 8 * 60
	defaultDaysPerMonth   = 20
)

func durationFactors(props *Properties) (minPerDay, minPerWeek, daysPerMonth float64) {
	if props != nil {
		minPerDay = float64(props.MinutesPerDay)
		minPerWeek = float64(props.MinutesPerWeek)
		daysPerMonth = float64(props.DaysPerMonth)
	}
	if minPerDay <= 0 {
		minPerDay = defaultMinutesPerDay
	}
	if minPerWeek <= 0 {
		minPerWeek = defaultMinutesPerWeek
	}
	if daysPerMonth <= 0 {
		daysPerMonth = defaultDaysPerMonth
	}
	return minPerDay, minPerWeek, daysPerMonth
}

func minutesPerUnit(u TimeUnit, props *Properties) float64 {
	minPerDay, minPerWeek, daysPerMonth := durationFactors(props)
	switch u {
	case Minutes, ElapsedMinutes:
		return 1
	case Hours, ElapsedHours:
		return 60
	case Days:
		return minPerDay
	case ElapsedDays:
		return 24 * 60
	case Weeks:
		return minPerWeek
	case ElapsedWeeks:
		return 7 * 24 * 60
	case Months:
		return minPerDay * daysPerMonth
	case ElapsedMonths:
		return 30 * 24 * 60
	case Years:
		return minPerWeek * 52
	case ElapsedYears:
		return 365 * 24 * 60
	default:
		return 0
	}
}

// Minutes returns the duration expressed in minutes using props' conversion
// settings (falling back to MS Project's 8h/day, 40h/week, 20d/month defaults
// when props is nil or leaves them unset). Percentage durations return 0.
func (d Duration) Minutes(props *Properties) float64 {
	return d.Amount * minutesPerUnit(d.Units, props)
}

// Hours returns the duration expressed in hours using props' conversion
// settings. Percentage durations return 0.
func (d Duration) Hours(props *Properties) float64 {
	return d.Minutes(props) / 60
}

// Convert converts the duration into target units using props' conversion
// settings. If d.Units already matches to, d is returned unchanged.
func (d Duration) Convert(to TimeUnit, props *Properties) Duration {
	if d.Units == to {
		return d
	}
	dst := minutesPerUnit(to, props)
	if dst == 0 {
		return Duration{Units: to}
	}
	return Duration{Amount: d.Minutes(props) / dst, Units: to}
}
