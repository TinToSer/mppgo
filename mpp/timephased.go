// Authored By: TinToSer (github.com/tintoser)
// Developed by: Claude Sonnet

package mpp

import (
	"math"
	"sort"
	"time"

	"github.com/tintoser/mppgo/project"
)

// Var-data type keys for an assignment's timephased data. Sourced from MPXJ's
// MPPAssignmentField / MPP14 field map (see NOTICE).
const (
	assignmentTimephasedPlannedWorkVarType         = 49
	assignmentTimephasedActualWorkVarType          = 50
	assignmentTimephasedActualOvertimeWorkVarType  = 51
	assignmentTimephasedBaselineWorkVarType        = 52
	assignmentTimephasedBaselineCostVarType        = 53
	assignmentTimephasedActualIrregularWorkVarType = 87
	assignmentTimephasedActualCostVarType          = 144
	assignmentTimephasedBudgetWorkVarType          = 671
	assignmentTimephasedBudgetCostVarType          = 672
)

// assignmentTimephasedBaselineVarKeys are the {work, cost} var-data type
// keys for Baseline1..Baseline10's timephased data. Sourced from MPXJ's
// MPP14 field map (see NOTICE).
var assignmentTimephasedBaselineVarKeys = [11][2]int{
	{}, // index 0 unused: the primary baseline uses the constants above
	{291, 292}, {300, 301}, {309, 310}, {318, 319}, {327, 328},
	{336, 337}, {345, 346}, {354, 355}, {363, 364}, {372, 373},
}

// assignmentTimephasedBaselineBudgetVarKeys are the {budgetWork, budgetCost}
// var-data type keys for Baseline0..Baseline10's timephased budget data.
// Sourced from MPXJ's MPPAssignmentField (see NOTICE).
var assignmentTimephasedBaselineBudgetVarKeys = [11][2]int{
	{675, 676},
	{679, 680}, {683, 684}, {687, 688}, {691, 692}, {695, 696},
	{699, 700}, {703, 704}, {707, 708}, {711, 712}, {715, 716},
}

// taskTimephasedBaselineVarKeys are the {work, cost} var-data type keys in
// TBkndTask/Var2Data for task-level timephased baseline data (Baseline0..10).
// MS Project stores these in the same 20-byte block encoding as assignment
// baseline work/cost.
var taskTimephasedBaselineVarKeys = [11][2]int{
	{173, 174},
	{491, 492}, {502, 503}, {513, 514}, {524, 525}, {535, 536},
	{553, 554}, {564, 565}, {575, 576}, {586, 587}, {597, 598},
}

// baselineZeroSentinel is the magnitude below which MS Project's raw baseline
// cumulative work (thousandths of a minute) or cost (hundredths of a currency
// unit) double represents a zero sentinel (MS Project writes -1e-6, i.e.
// 0xbeb0c6f7a0b5ed8d, in unset/zero baseline blocks).
const baselineZeroSentinel = 1e-3

// readTimephasedPlannedWork decodes an assignment's planned (scheduled, or
// once work has started, remaining) work, spread across time — the day by
// day breakdown MS Project's Task Usage/Resource Usage views show.
//
// data is the assignment's own var-data blob (a nil blob, or one too short
// to contain a header, yields no items — a task with no duration, or with
// no remaining work, has neither). periodStart/periodFinish bound the
// remaining work (typically Resume..Finish, falling back to Start..Finish),
// and calendar is the calendar to resolve elapsed-time spans against (see
// project.File.AssignmentCalendar).
func readTimephasedPlannedWork(calendar *project.Calendar, periodStart, periodFinish time.Time, data []byte) []project.TimephasedWork {
	if calendar == nil || len(data) < 24 {
		return nil
	}

	blockCount := getShort(data, 0)
	var items []project.TimephasedWork

	if blockCount == 0 {
		// A block count of zero means the whole assignment is one span,
		// described by the header (summary) block alone.
		totalWorkSeconds := round(getDouble(data, 16) * 60 / 1000)
		if totalWorkSeconds == 0 {
			return nil
		}
		elapsedSeconds := round(calendar.WorkMinutesBetween(periodStart, periodFinish) * 60)
		perHour := workPerHourMinutes(totalWorkSeconds, elapsedSeconds)
		items = append(items, project.TimephasedWork{
			Start:   periodStart,
			Finish:  periodFinish,
			Total:   project.Duration{Amount: totalWorkSeconds / 60, Units: project.Minutes},
			PerHour: project.Duration{Amount: perHour, Units: project.Minutes},
		})
		return removeZeroLengthWork(items)
	}

	// The regular case: a summary block (skipped) followed by blockCount
	// 28-byte blocks, each carrying the cumulative work and cumulative
	// elapsed time as of the end of that block.
	const blockSize = 28
	offset := 16 + blockSize
	var previousWorkSeconds, previousElapsedSeconds float64
	start := periodStart

	for count := 0; count < blockCount && offset+blockSize <= len(data); count++ {
		cumulativeWorkSeconds := round(getDouble(data, offset) * 60 / 1000)
		workSecondsThisPeriod := cumulativeWorkSeconds - previousWorkSeconds
		cumulativeElapsedSeconds := round(float64(getInt(data, offset+24)) * 60 / 80)
		elapsedSecondsThisPeriod := cumulativeElapsedSeconds - previousElapsedSeconds

		end := calendar.AdvanceByWork(start, elapsedSecondsThisPeriod/60)
		perHour := workPerHourMinutes(workSecondsThisPeriod, elapsedSecondsThisPeriod)

		if workSecondsThisPeriod >= 1 || !start.Equal(end) {
			items = append(items, project.TimephasedWork{
				Start:   start,
				Finish:  end,
				Total:   project.Duration{Amount: workSecondsThisPeriod / 60, Units: project.Minutes},
				PerHour: project.Duration{Amount: perHour, Units: project.Minutes},
			})
		}

		start = calendar.NextWorkStart(end)
		previousWorkSeconds = cumulativeWorkSeconds
		previousElapsedSeconds = cumulativeElapsedSeconds
		offset += blockSize
	}

	return removeZeroLengthWork(items)
}

// readTimephasedBaselineWork decodes one baseline snapshot's timephased
// work — data captured when "Set Baseline" was last run, not MS Project's
// live/current schedule, so it is read against the baseline calendar rather
// than recomputed from the live assignment calendar.
func readTimephasedBaselineWork(calendar *project.Calendar, data []byte) []project.TimephasedWork {
	if calendar == nil || len(data) < 48 {
		return nil
	}

	blockCount := getShort(data, 0)
	if blockCount <= 2 {
		return nil
	}
	start := getTimestampFromTenths(data, 44)
	const blockSize = 20
	offset := 48
	var cumulativeWork float64
	var items []project.TimephasedWork

	// The first and last blocks are summaries, not data; blockCount counts
	// every block including those two.
	for i := 0; i < blockCount-2 && offset+blockSize <= len(data); i++ {
		raw := getDouble(data, offset)
		if math.Abs(raw) < baselineZeroSentinel {
			raw = 0
		}
		currentCumulativeWork := raw / 1000
		workThisPeriod := currentCumulativeWork - cumulativeWork
		end := getTimestampFromTenths(data, offset+16)

		var perHour float64
		if workThisPeriod != 0 {
			calendarMinutes := calendar.WorkMinutesBetween(start, end)
			if calendarMinutes == 0 {
				calendarMinutes = end.Sub(start).Minutes()
			}
			if calendarMinutes != 0 {
				perHour = (workThisPeriod * 60) / calendarMinutes
			}
		}

		items = append(items, project.TimephasedWork{
			Start:   start,
			Finish:  end,
			Total:   project.Duration{Amount: workThisPeriod, Units: project.Minutes},
			PerHour: project.Duration{Amount: perHour, Units: project.Minutes},
		})

		start = end
		cumulativeWork = currentCumulativeWork
		offset += blockSize
	}

	if math.Abs(cumulativeWork) < 1e-6 {
		return nil
	}
	return removeZeroLengthWork(items)
}

// readTimephasedBaselineCost decodes one baseline (or editable actual/budget)
// timephased cost blob. See readTimephasedBaselineWork.
func readTimephasedBaselineCost(calendar *project.Calendar, data []byte) []project.TimephasedCost {
	if calendar == nil || len(data) < 36 {
		return nil
	}

	blockCount := getShort(data, 0)
	if blockCount <= 2 {
		return nil
	}
	start := getTimestampFromTenths(data, 32)
	const blockSize = 20
	offset := 36
	var cumulativeCost float64
	var items []project.TimephasedCost

	for i := 0; i < blockCount-2 && offset+blockSize <= len(data); i++ {
		end := getTimestampFromTenths(data, offset+16)
		raw := getDouble(data, offset+8)
		if math.Abs(raw) < baselineZeroSentinel {
			raw = 0
		}
		costThisPeriod := raw - cumulativeCost

		var perHour float64
		if costThisPeriod != 0 {
			calendarMinutes := calendar.WorkMinutesBetween(start, end)
			if calendarMinutes == 0 {
				calendarMinutes = end.Sub(start).Minutes()
			}
			if calendarMinutes != 0 {
				perHour = (costThisPeriod * 60) / calendarMinutes
			}
		}

		items = append(items, project.TimephasedCost{
			Start:   start,
			Finish:  end,
			Total:   costThisPeriod / 100,
			PerHour: perHour / 100,
		})

		cumulativeCost = raw
		start = end
		offset += blockSize
	}

	if math.Abs(cumulativeCost) < 1e-6 {
		return nil
	}
	return removeZeroLengthCost(items)
}

// workPerHourMinutes computes minutes-of-work-per-elapsed-hour, MS
// Project's own "per hour" figure for a timephased span, guarding the
// elapsed side against zero (a valid, if unhelpful, input rather than
// something to divide by).
func workPerHourMinutes(workSeconds, elapsedSeconds float64) float64 {
	if elapsedSeconds == 0 {
		return 0
	}
	return (workSeconds * 60) / elapsedSeconds
}

// removeZeroLengthWork drops spans whose start equals their finish —
// bookkeeping artifacts in the source data, not real (if empty) periods of
// work.
func removeZeroLengthWork(items []project.TimephasedWork) []project.TimephasedWork {
	out := items[:0]
	for _, it := range items {
		if !it.Start.Equal(it.Finish) {
			out = append(out, it)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func removeZeroLengthCost(items []project.TimephasedCost) []project.TimephasedCost {
	out := items[:0]
	for _, it := range items {
		if !it.Start.Equal(it.Finish) {
			out = append(out, it)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// round matches Java's Math.round(double): floor(v + 0.5), which for a
// negative tie (-2.5) rounds toward positive infinity (-2), not away from
// zero. Timephased amounts are cumulative and effectively always
// non-negative in practice, but this keeps the arithmetic bit-for-bit
// consistent with the reference implementation regardless.
func round(v float64) float64 {
	return math.Floor(v + 0.5)
}

type timeRange struct{ start, end time.Time }

// Bounds to guard against corrupt or fuzzed binary blobs.
const (
	timephasedSpliceLimit  = 100000
	additionalHoursMaxDays = 36500 // ~100 years
)

// readTimephasedCompleteWork decodes an assignment's actual (complete)
// work, a port of MPXJ's TimephasedDataFactory.getCompleteWork and
// TimephasedAdditionalHoursHelper.
//
// Actual work is represented by two blocks: regular holds cumulative work and
// elapsed time per period, while irregular (additional working hours) lists
// periods where actual work occurred outside normal calendar hours (weekends,
// holidays, after-hours). We build a temporary derived calendar adding those
// non-working hours so elapsed-time advancement matches MS Project, then split
// the resulting spans back against the original calendar so downstream
// segmentation using the original calendar remains exact.
func readTimephasedCompleteWork(originalCal *project.Calendar, a *project.Assignment, regular, irregular []byte) []project.TimephasedWork {
	if originalCal == nil || len(regular) <= 26 || getShort(regular, 0) == 0 {
		return nil
	}

	workingCal, additionalHours := populateAdditionalWorkingHours(originalCal, irregular)

	periodStart := a.Start
	latestDate := assignmentLatestDate(a)

	var totalWorkSeconds, elapsedSeconds int64
	var list []project.TimephasedWork
	blockCount := getShort(regular, 0)
	totalElapsedSeconds := roundInt(float64(getInt(regular, 24)) * 60 / 80)

	offset := 36
	for count := 0; count < blockCount && offset+20 <= len(regular); count++ {
		workSecondsAtEnd := roundInt(getDouble(regular, offset) * 60 / 1000)
		elapsedSecondsAtEnd := roundInt(float64(getInt(regular, offset+16)) * 60 / 80)
		if elapsedSecondsAtEnd < 0 || elapsedSecondsAtEnd > totalElapsedSeconds {
			elapsedSecondsAtEnd = 0
		}
		workSecondsThisPeriod := workSecondsAtEnd - totalWorkSeconds
		elapsedSecondsThisPeriod := elapsedSecondsAtEnd - elapsedSeconds

		periodEnd := workingCal.AdvanceByWork(periodStart, float64(elapsedSecondsThisPeriod)/60)
		if !latestDate.IsZero() && periodEnd.After(latestDate) {
			periodEnd = latestDate
		}

		perHour := workPerHourMinutes(float64(workSecondsThisPeriod), float64(elapsedSecondsThisPeriod))
		list = append(list, project.TimephasedWork{
			Start:   periodStart,
			Finish:  periodEnd,
			Total:   project.Duration{Amount: float64(workSecondsThisPeriod) / 60, Units: project.Minutes},
			PerHour: project.Duration{Amount: perHour, Units: project.Minutes},
		})

		if !latestDate.IsZero() && periodEnd.Equal(latestDate) {
			break
		}

		totalWorkSeconds = workSecondsAtEnd
		elapsedSeconds = elapsedSecondsAtEnd
		periodStart = workingCal.NextWorkStart(periodEnd)

		if !latestDate.IsZero() && periodStart.After(latestDate) {
			break
		}

		offset += 20
	}

	var totalWork float64
	for _, item := range list {
		totalWork += item.Total.Amount
	}
	if totalWork == 0 {
		return nil
	}

	list = splitAdditionalHoursItems(originalCal, list, additionalHours)

	// Drop zero-work spans falling entirely in non-working time, and empty spans.
	filtered := list[:0]
	for _, it := range list {
		if it.Start.Equal(it.Finish) {
			continue
		}
		if it.Total.Amount == 0 && originalCal.WorkMinutesBetween(it.Start, it.Finish) == 0 {
			continue
		}
		filtered = append(filtered, it)
	}
	if len(filtered) == 0 {
		return nil
	}
	return filtered
}

// assignmentLatestDate returns the latest instant at which actual work can
// finish: Resume if set, else ActualFinish, else Finish (matching MPXJ's
// TimephasedDataFactory.getAssignmentLatestDate).
func assignmentLatestDate(a *project.Assignment) time.Time {
	if !a.Resume.IsZero() {
		return a.Resume
	}
	if !a.ActualFinish.IsZero() {
		return a.ActualFinish
	}
	return a.Finish
}

// populateAdditionalWorkingHours parses the irregular-hours block, subtracts
// hours already working in originalCal, and returns a temporary derived
// calendar containing those additional hours as single-day exceptions together
// with the sorted, non-overlapping non-working time ranges.
func populateAdditionalWorkingHours(originalCal *project.Calendar, irregular []byte) (*project.Calendar, []timeRange) {
	if len(irregular) < 16 {
		return originalCal, nil
	}
	count := getShort(irregular, 0)
	if count == 0 {
		return originalCal, nil
	}

	var additional []timeRange
	offset := 16
	daysUsed := 0
	for i := 0; i < count && offset+8 <= len(irregular) && daysUsed < additionalHoursMaxDays; i++ {
		start, ok1 := getTimestamp(irregular, offset)
		end, ok2 := getTimestamp(irregular, offset+4)
		offset += 8
		if !ok1 || !ok2 || !end.After(start) {
			continue
		}
		for _, dayRange := range splitIntoDayRanges(start, end, additionalHoursMaxDays-daysUsed) {
			daysUsed++
			day := time.Date(dayRange.start.Year(), dayRange.start.Month(), dayRange.start.Day(), 0, 0, 0, 0, dayRange.start.Location())
			additional = append(additional, subtractCalendarHours(originalCal.HoursOn(day), day, dayRange)...)
		}
	}

	if len(additional) == 0 {
		return originalCal, nil
	}

	sort.Slice(additional, func(i, j int) bool {
		if !additional[i].start.Equal(additional[j].start) {
			return additional[i].start.Before(additional[j].start)
		}
		return additional[i].end.Before(additional[j].end)
	})
	additional = mergeSameDayTimeRanges(additional)

	return buildAdditionalHoursCalendar(originalCal, additional), additional
}

// splitIntoDayRanges splits [start, end) into single-calendar-day ranges.
func splitIntoDayRanges(start, end time.Time, maxDays int) []timeRange {
	if !end.After(start) || maxDays <= 0 {
		return nil
	}
	var out []timeRange
	cur := start
	for len(out) < maxDays {
		sy, sm, sd := cur.Date()
		ey, em, ed := end.Date()
		if sy == ey && sm == em && sd == ed {
			break
		}
		nextMidnight := time.Date(sy, sm, sd+1, 0, 0, 0, 0, cur.Location())
		out = append(out, timeRange{start: cur, end: nextMidnight})
		cur = nextMidnight
	}
	if !cur.Equal(end) && len(out) < maxDays {
		out = append(out, timeRange{start: cur, end: end})
	}
	return out
}

// subtractCalendarHours returns the sub-ranges of r (within a single day)
// that do not overlap any existing working period in existing.
func subtractCalendarHours(existing []project.TimeRange, day time.Time, r timeRange) []timeRange {
	rs := r.start.Sub(day)
	re := r.end.Sub(day)
	if re <= rs {
		return nil
	}
	if len(existing) == 0 {
		return []timeRange{r}
	}

	sorted := append([]project.TimeRange(nil), existing...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Start != sorted[j].Start {
			return sorted[i].Start < sorted[j].Start
		}
		return sorted[i].End < sorted[j].End
	})

	var out []timeRange
	for _, ex := range sorted {
		if ex.End <= ex.Start {
			continue
		}
		if ex.End <= rs {
			continue
		}
		if ex.Start >= re {
			break
		}
		if rs < ex.Start {
			out = append(out, timeRange{start: day.Add(rs), end: day.Add(ex.Start)})
		}
		if ex.End >= re {
			rs = re
			break
		}
		rs = ex.End
	}
	if rs < re {
		out = append(out, timeRange{start: day.Add(rs), end: day.Add(re)})
	}
	return out
}

// mergeSameDayTimeRanges merges overlapping or contiguous single-day ranges
// that fall on the same calendar day. Input must be sorted by start.
func mergeSameDayTimeRanges(ranges []timeRange) []timeRange {
	if len(ranges) < 2 {
		return ranges
	}
	out := ranges[:1]
	for _, r := range ranges[1:] {
		last := &out[len(out)-1]
		y1, m1, d1 := last.start.Date()
		y2, m2, d2 := r.start.Date()
		if y1 == y2 && m1 == m2 && d1 == d2 && !r.start.After(last.end) {
			if r.end.After(last.end) {
				last.end = r.end
			}
			continue
		}
		out = append(out, r)
	}
	return out
}

// buildAdditionalHoursCalendar derives a temporary child calendar from parent
// with single-day working exceptions combining parent's hours and ranges.
func buildAdditionalHoursCalendar(parent *project.Calendar, ranges []timeRange) *project.Calendar {
	if len(ranges) == 0 {
		return parent
	}
	cal := project.NewCalendar()
	cal.Parent = parent

	var days []time.Time
	byDay := make(map[time.Time][]project.TimeRange)
	for _, r := range ranges {
		day := time.Date(r.start.Year(), r.start.Month(), r.start.Day(), 0, 0, 0, 0, r.start.Location())
		if _, exists := byDay[day]; !exists {
			days = append(days, day)
		}
		byDay[day] = append(byDay[day], project.TimeRange{Start: r.start.Sub(day), End: r.end.Sub(day)})
	}
	sort.Slice(days, func(i, j int) bool { return days[i].Before(days[j]) })

	for _, day := range days {
		hours := append([]project.TimeRange(nil), parent.HoursOn(day)...)
		hours = append(hours, byDay[day]...)
		hours = sortAndMergeTimeRanges(hours)
		cal.Exceptions = append(cal.Exceptions, &project.CalendarException{
			FromDate: day,
			ToDate:   day,
			Ranges:   hours,
		})
	}
	return cal
}

func sortAndMergeTimeRanges(hours []project.TimeRange) []project.TimeRange {
	if len(hours) < 2 {
		return hours
	}
	sort.Slice(hours, func(i, j int) bool {
		if hours[i].Start != hours[j].Start {
			return hours[i].Start < hours[j].Start
		}
		return hours[i].End < hours[j].End
	})
	merged := hours[:1]
	for _, r := range hours[1:] {
		last := &merged[len(merged)-1]
		if r.Start <= last.End {
			if r.End > last.End {
				last.End = r.End
			}
		} else {
			merged = append(merged, r)
		}
	}
	return merged
}

// splitAdditionalHoursItems splits decoded actual work spans around
// non-working additional-hours ranges so each resulting span lies either
// entirely inside normal calendar hours or entirely inside a non-working
// additional-hours range (a port of MPXJ's TimephasedAdditionalHoursHelper.splitItems).
func splitAdditionalHoursItems(originalCal *project.Calendar, items []project.TimephasedWork, ranges []timeRange) []project.TimephasedWork {
	if len(items) == 0 || len(ranges) == 0 {
		return items
	}
	if items[0].Start.After(ranges[len(ranges)-1].end) || items[len(items)-1].Finish.Before(ranges[0].start) {
		return items
	}

	var result []project.TimephasedWork
	itemIdx, rangeIdx := 0, 0
	item := items[0]
	hasItem := true
	r := ranges[0]
	iterations := 0

	for hasItem && rangeIdx < len(ranges) && iterations < timephasedSpliceLimit {
		iterations++
		if !item.Finish.After(r.start) {
			result = append(result, item)
			itemIdx++
			if itemIdx < len(items) {
				item = items[itemIdx]
			} else {
				hasItem = false
			}
			continue
		}

		if !item.Start.Before(r.end) {
			rangeIdx++
			if rangeIdx < len(ranges) {
				r = ranges[rangeIdx]
			}
			continue
		}

		if item.Start.Before(r.start) {
			durMin := originalCal.WorkMinutesBetween(item.Start, r.start)
			partTotal := (durMin * item.PerHour.Amount) / 60.0
			result = append(result, project.TimephasedWork{
				Start:   item.Start,
				Finish:  r.start,
				Total:   project.Duration{Amount: partTotal, Units: project.Minutes},
				PerHour: item.PerHour,
			})
			rem := item.Total.Amount - partTotal
			if rem < 0 {
				rem = 0
			}
			item.Start = r.start
			item.Total = project.Duration{Amount: rem, Units: project.Minutes}
			continue
		}

		if item.Finish.After(r.end) {
			durMin := r.end.Sub(item.Start).Seconds() / 60.0
			partTotal := (durMin * item.PerHour.Amount) / 60.0
			result = append(result, project.TimephasedWork{
				Start:   item.Start,
				Finish:  r.end,
				Total:   project.Duration{Amount: partTotal, Units: project.Minutes},
				PerHour: item.PerHour,
			})
			rem := item.Total.Amount - partTotal
			if rem < 0 {
				rem = 0
			}
			item.Start = r.end
			item.Total = project.Duration{Amount: rem, Units: project.Minutes}
			continue
		}

		// Item falls entirely within the non-working range.
		result = append(result, item)
		itemIdx++
		if itemIdx < len(items) {
			item = items[itemIdx]
		} else {
			hasItem = false
		}
	}

	if hasItem {
		result = append(result, item)
		itemIdx++
	}
	for itemIdx < len(items) {
		result = append(result, items[itemIdx])
		itemIdx++
	}
	return result
}

// roundInt is Java's Math.round(double) as an int64.
func roundInt(v float64) int64 {
	return int64(math.Floor(v + 0.5))
}
