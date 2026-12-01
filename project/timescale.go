// Authored By: TinToSer (github.com/tintoser)
// Developed by: Claude Sonnet

package project

import "time"

// DateRange is a half-open time interval [Start, End) — a timestamp t falls
// inside the range when !t.Before(Start) && t.Before(End). Matches MPXJ's
// LocalDateTimeRange convention for timescale buckets.
type DateRange struct {
	Start time.Time
	End   time.Time
}

// IsZero reports whether the range has an unset start or end, or is empty.
func (r DateRange) IsZero() bool {
	return r.Start.IsZero() || r.End.IsZero() || !r.End.After(r.Start)
}

// Contains reports whether t lies in [Start, End).
func (r DateRange) Contains(t time.Time) bool {
	return !t.Before(r.Start) && t.Before(r.End)
}

// Intersects reports whether r and other share a non-empty overlap.
func (r DateRange) Intersects(other DateRange) bool {
	return r.Start.Before(other.End) && other.Start.Before(r.End)
}

// Intersection returns the overlapping sub-range of r and other, and whether
// one exists.
func (r DateRange) Intersection(other DateRange) (DateRange, bool) {
	s := r.Start
	if other.Start.After(s) {
		s = other.Start
	}
	e := r.End
	if other.End.Before(e) {
		e = other.End
	}
	if !e.After(s) {
		return DateRange{}, false
	}
	return DateRange{Start: s, End: e}, true
}

// TimescaleUnits selects the bucket granularity for CreateTimescale and
// S-curve aggregation, mirroring MPXJ's TimescaleUnits.
type TimescaleUnits int

const (
	TimescaleDays TimescaleUnits = iota + 1
	TimescaleWeeks
	TimescaleThirdsOfMonths
	TimescaleMonths
	TimescaleQuarters
	TimescaleHalfYears
	TimescaleYears
	TimescaleHours
	TimescaleMinutes
)

const maxTimescaleRanges = 100000

// CreateTimescale returns consecutive half-open DateRange buckets covering
// [start, end] at the requested timescale granularity, mirroring MPXJ's
// TimescaleHelper.createTimescale(start, end, units).
//
// The first bucket is aligned to the start of the enclosing unit (e.g., first
// day of the month at 00:00 for TimescaleMonths, weekStart on or before start
// for TimescaleWeeks). The final bucket ends at or after end. If units is 0,
// TimescaleDays is used.
func CreateTimescale(start, end time.Time, units TimescaleUnits, weekStart time.Weekday) []DateRange {
	if start.IsZero() || end.IsZero() || end.Before(start) {
		return nil
	}
	if units == 0 {
		units = TimescaleDays
	}
	cur := alignTimescaleStart(start, units, weekStart)
	var out []DateRange
	for i := 0; i < maxTimescaleRanges; i++ {
		next := advanceTimescale(cur, i, units)
		out = append(out, DateRange{Start: cur, End: next})
		cur = next
		if !end.After(next) {
			break
		}
	}
	return out
}

// CreateTimescaleCount returns count consecutive half-open DateRange buckets
// starting from the bucket containing start, mirroring MPXJ's
// TimescaleHelper.createTimescale(start, count, units).
func CreateTimescaleCount(start time.Time, count int, units TimescaleUnits, weekStart time.Weekday) []DateRange {
	if start.IsZero() || count <= 0 {
		return nil
	}
	if count > maxTimescaleRanges {
		count = maxTimescaleRanges
	}
	if units == 0 {
		units = TimescaleDays
	}
	cur := alignTimescaleStart(start, units, weekStart)
	out := make([]DateRange, 0, count)
	for i := 0; i < count; i++ {
		next := advanceTimescale(cur, i, units)
		out = append(out, DateRange{Start: cur, End: next})
		cur = next
	}
	return out
}

// CalendarMonths returns consecutive calendar-month DateRange buckets
// [YYYY-MM-01 00:00, next month 00:00) covering [start, end].
func CalendarMonths(start, end time.Time) []DateRange {
	return CreateTimescale(start, end, TimescaleMonths, time.Monday)
}

func alignTimescaleStart(t time.Time, units TimescaleUnits, weekStart time.Weekday) time.Time {
	loc := t.Location()
	switch units {
	case TimescaleMinutes:
		return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), 0, 0, loc)
	case TimescaleHours:
		return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), 0, 0, 0, loc)
	case TimescaleWeeks:
		midnight := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
		back := (int(midnight.Weekday()) - int(weekStart) + 7) % 7
		return midnight.AddDate(0, 0, -back)
	case TimescaleThirdsOfMonths, TimescaleMonths:
		return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, loc)
	case TimescaleQuarters:
		startMonth := time.Month(((int(t.Month())-1)/3)*3 + 1)
		return time.Date(t.Year(), startMonth, 1, 0, 0, 0, 0, loc)
	case TimescaleHalfYears:
		startMonth := time.Month(((int(t.Month())-1)/6)*6 + 1)
		return time.Date(t.Year(), startMonth, 1, 0, 0, 0, 0, loc)
	case TimescaleYears:
		return time.Date(t.Year(), time.January, 1, 0, 0, 0, 0, loc)
	default: // TimescaleDays
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
	}
}

func advanceTimescale(start time.Time, index int, units TimescaleUnits) time.Time {
	switch units {
	case TimescaleMinutes:
		return start.Add(time.Minute)
	case TimescaleHours:
		return start.Add(time.Hour)
	case TimescaleWeeks:
		return start.AddDate(0, 0, 7)
	case TimescaleThirdsOfMonths:
		if (index+1)%3 == 0 {
			return time.Date(start.Year(), start.Month(), 1, 0, 0, 0, 0, start.Location()).AddDate(0, 1, 0)
		}
		return start.AddDate(0, 0, 10)
	case TimescaleMonths:
		return start.AddDate(0, 1, 0)
	case TimescaleQuarters:
		return start.AddDate(0, 3, 0)
	case TimescaleHalfYears:
		return start.AddDate(0, 6, 0)
	case TimescaleYears:
		return start.AddDate(1, 0, 0)
	default: // TimescaleDays
		return start.AddDate(0, 0, 1)
	}
}

// ProjectDateRange returns the full [earliest, latest] span covering the
// project's schedule, actuals, late dates, baselines, and stored timephased
// spans. Returns the zero DateRange if no dates are populated.
func (f *File) ProjectDateRange() DateRange {
	var minT, maxT time.Time
	expand := func(t time.Time) {
		if t.IsZero() {
			return
		}
		if minT.IsZero() || t.Before(minT) {
			minT = t
		}
		if maxT.IsZero() || t.After(maxT) {
			maxT = t
		}
	}
	expandBaseline := func(b *Baseline) {
		if b == nil {
			return
		}
		expand(b.Start)
		expand(b.Finish)
	}
	expandWork := func(spans []TimephasedWork) {
		for _, s := range spans {
			expand(s.Start)
			expand(s.Finish)
		}
	}
	expandCost := func(spans []TimephasedCost) {
		for _, s := range spans {
			expand(s.Start)
			expand(s.Finish)
		}
	}

	if f.Properties != nil {
		expand(f.Properties.StartDate)
		expand(f.Properties.FinishDate)
	}
	for _, t := range f.Tasks {
		if t.Inactive {
			continue
		}
		expand(t.Start)
		expand(t.Finish)
		expand(t.EarlyStart)
		expand(t.EarlyFinish)
		expand(t.LateStart)
		expand(t.LateFinish)
		expand(t.ActualStart)
		expand(t.ActualFinish)
		expandBaseline(t.Baseline)
		for _, b := range t.Baselines {
			expandBaseline(b)
		}
		for _, spans := range t.TimephasedBaselineWork {
			expandWork(spans)
		}
		for _, spans := range t.TimephasedBaselineCost {
			expandCost(spans)
		}
	}
	for _, a := range f.Assignments {
		if t := f.TaskByID(a.TaskUniqueID); t != nil && t.Inactive {
			continue
		}
		expand(a.Start)
		expand(a.Finish)
		expand(a.ActualStart)
		expand(a.ActualFinish)
		expandBaseline(a.Baseline)
		for _, b := range a.Baselines {
			expandBaseline(b)
		}
		expandWork(a.TimephasedWork)
		expandWork(a.TimephasedActualWork)
		expandWork(a.TimephasedActualOvertimeWork)
		expandCost(a.TimephasedActualCost)
		for _, spans := range a.TimephasedBaselineWork {
			expandWork(spans)
		}
		for _, spans := range a.TimephasedBaselineCost {
			expandCost(spans)
		}
	}

	if minT.IsZero() {
		return DateRange{}
	}
	return DateRange{Start: minT, End: maxT}
}

// ProjectMonths returns consecutive calendar-month DateRange buckets covering
// f.ProjectDateRange().
func (f *File) ProjectMonths() []DateRange {
	r := f.ProjectDateRange()
	if r.Start.IsZero() {
		return nil
	}
	return CalendarMonths(r.Start, r.End)
}
