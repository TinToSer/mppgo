// Authored By: TinToSer (github.com/tintoser)
// Developed by: Claude Sonnet

package project

import "time"

// MonthlyWork summarizes one calendar month of an assignment's work (in hours),
// suitable for feeding directly into S-curves and earned-value charts.
type MonthlyWork struct {
	Month              time.Time // first day of the calendar month (00:00:00)
	Planned            float64   // Actual + Remaining (current/early schedule)
	Remaining          float64   // Remaining scheduled work (early)
	Actual             float64   // Actual work (regular + overtime)
	Baseline           float64   // Baseline work for the selected baseline index
	Late               float64   // Actual + Remaining shifted to the task's late window
	CumulativePlanned  float64
	CumulativeActual   float64
	CumulativeBaseline float64
	CumulativeLate     float64
}

// SCurveWeight selects the unit weighted across periods by File.SCurve.
type SCurveWeight int

const (
	// WeightWork weights each period by effort (hours), using decoded
	// timephased spans where present and calendar-aware proration otherwise.
	WeightWork SCurveWeight = iota
	// WeightCost weights each period by currency cost (assignment costs via
	// cost rate tables / accrual / editable actuals, plus task fixed costs).
	WeightCost
	// WeightDuration weights each period by task working duration (hours),
	// split across buckets using each task's effective calendar.
	WeightDuration
)

// SCurveOptions configures File.SCurve.
type SCurveOptions struct {
	// Weight chooses Work (default), Cost, or Duration weighting.
	Weight SCurveWeight
	// Baseline chooses which baseline snapshot to include: 0 = primary
	// Baseline (default), 1..10 = Baseline1..Baseline10.
	Baseline int
	// Units selects the timescale bucket granularity when Ranges is empty.
	// Defaults to TimescaleMonths.
	Units TimescaleUnits
	// Ranges optionally supplies explicit ordered, non-overlapping buckets.
	// When empty, buckets covering ProjectDateRange() in Units are generated.
	Ranges []DateRange
	// TaskFilter optionally restricts the curve to leaf tasks matching the
	// predicate (for example, one WBS subtree or resource group). Inactive
	// and summary tasks are always excluded from leaf aggregation.
	TaskFilter func(*Task) bool
}

// SCurvePoint is one period bucket in an S-curve produced by File.SCurve.
type SCurvePoint struct {
	Start              time.Time
	End                time.Time
	Planned            float64 // incremental Early/Current (Actual + Remaining)
	Remaining          float64 // incremental Remaining (Early)
	Actual             float64 // incremental Actual
	Baseline           float64 // incremental Baseline
	Late               float64 // incremental Late (Actual + LateRemaining)
	LateRemaining      float64 // incremental Remaining shifted to late window
	CumulativePlanned  float64
	CumulativeActual   float64
	CumulativeBaseline float64
	CumulativeLate     float64
}

// --- Assignment-level timephased work helpers ---

// AssignmentTimephasedActualWork returns the assignment's actual work
// (regular + overtime) distributed across ranges, in targetUnits.
// Uses decoded TimephasedActualWork/TimephasedActualOvertimeWork when present
// and falls back to a calendar-aware flat spread of ActualWork when absent.
func (f *File) AssignmentTimephasedActualWork(a *Assignment, ranges []DateRange, targetUnits TimeUnit) []Duration {
	if a == nil || len(ranges) == 0 {
		return nil
	}
	return hoursToDurations(f.assignmentActualWorkHours(a, ranges), targetUnits, f.Properties)
}

// AssignmentTimephasedRemainingWork returns the assignment's remaining work
// distributed across ranges, in targetUnits. Uses TimephasedWork when present
// and falls back to a calendar-aware flat spread of RemainingWork when absent
// and the assignment has not finished.
func (f *File) AssignmentTimephasedRemainingWork(a *Assignment, ranges []DateRange, targetUnits TimeUnit) []Duration {
	if a == nil || len(ranges) == 0 {
		return nil
	}
	return hoursToDurations(f.assignmentRemainingWorkHours(a, ranges), targetUnits, f.Properties)
}

// AssignmentTimephasedWork returns the assignment's total current scheduled
// work (Actual + Remaining) distributed across ranges, in targetUnits.
func (f *File) AssignmentTimephasedWork(a *Assignment, ranges []DateRange, targetUnits TimeUnit) []Duration {
	if a == nil || len(ranges) == 0 {
		return nil
	}
	act := f.assignmentActualWorkHours(a, ranges)
	rem := f.assignmentRemainingWorkHours(a, ranges)
	return hoursToDurations(AddFloats(act, rem), targetUnits, f.Properties)
}

// AssignmentTimephasedBaselineWork returns the assignment's baseline work
// (baseline 0 = primary Baseline, 1..10 = Baseline1..Baseline10) distributed
// across ranges, in targetUnits. Uses TimephasedBaselineWork[baseline] when
// stored; otherwise falls back to spreading the assignment's Baseline.Work
// across [Baseline.Start, Baseline.Finish] on the baseline calendar.
func (f *File) AssignmentTimephasedBaselineWork(a *Assignment, baseline int, ranges []DateRange, targetUnits TimeUnit) []Duration {
	if a == nil || len(ranges) == 0 {
		return nil
	}
	return hoursToDurations(f.assignmentBaselineWorkHours(a, baseline, ranges), targetUnits, f.Properties)
}

// AssignmentTimephasedLateRemainingWork returns the assignment's remaining
// work shifted to its parent task's late schedule window, in targetUnits.
func (f *File) AssignmentTimephasedLateRemainingWork(a *Assignment, ranges []DateRange, targetUnits TimeUnit) []Duration {
	if a == nil || len(ranges) == 0 {
		return nil
	}
	return hoursToDurations(f.assignmentLateRemainingWorkHours(a, ranges), targetUnits, f.Properties)
}

// AssignmentTimephasedLateWork returns the assignment's late-schedule work
// curve (Actual + LateRemaining) distributed across ranges, in targetUnits.
func (f *File) AssignmentTimephasedLateWork(a *Assignment, ranges []DateRange, targetUnits TimeUnit) []Duration {
	if a == nil || len(ranges) == 0 {
		return nil
	}
	act := f.assignmentActualWorkHours(a, ranges)
	lateRem := f.assignmentLateRemainingWorkHours(a, ranges)
	return hoursToDurations(AddFloats(act, lateRem), targetUnits, f.Properties)
}

// --- Assignment-level timephased cost helpers ---

// AssignmentTimephasedActualCost returns the assignment's actual cost per
// bucket in ranges. Uses TimephasedActualCost when EditableActualCosts is true
// and explicit spans are stored; otherwise derives cost from actual work, the
// resource's cost rate table, AccrueAt, CostPerUse, and Cost-resource rules.
func (f *File) AssignmentTimephasedActualCost(a *Assignment, ranges []DateRange) []float64 {
	if a == nil || len(ranges) == 0 {
		return nil
	}
	cal := f.AssignmentCalendar(a)
	if f.Properties != nil && f.Properties.EditableActualCosts && len(a.TimephasedActualCost) > 0 {
		return SegmentCost(cal, a.TimephasedActualCost, ranges)
	}
	res := f.ResourceByID(a.ResourceUniqueID)
	resType := WorkResource
	if res != nil {
		resType = res.Type
	}
	if a.ActualStart.IsZero() && a.ActualWork.Amount == 0 && a.ActualCost == 0 && resType != CostResource {
		return make([]float64, len(ranges))
	}
	if resType == CostResource {
		return f.assignmentCostResourceActualCost(a, cal, res, ranges)
	}
	switch resourceAccrueAt(res) {
	case "Start":
		out := make([]float64, len(ranges))
		if a.ActualCost != 0 {
			if idx := bucketForInstant(ranges, assignmentActualStart(a)); idx >= 0 {
				out[idx] = a.ActualCost
			}
		}
		return out
	case "End":
		out := make([]float64, len(ranges))
		if a.ActualCost != 0 && (!a.ActualFinish.IsZero() || a.RemainingWork.Amount == 0) {
			end := a.ActualFinish
			if end.IsZero() {
				end = a.Finish
			}
			if idx := bucketForEnd(ranges, end); idx >= 0 {
				out[idx] = a.ActualCost
			}
		}
		return out
	default: // Prorated
		regFn := func(r []DateRange) []float64 { return f.assignmentActualRegularWorkHours(a, r) }
		otFn := func(r []DateRange) []float64 { return f.assignmentActualOvertimeWorkHours(a, r) }
		if f.assignmentHasCostRates(a, res) {
			out := f.applyCostRateTable(a, res, ranges, regFn, otFn)
			if !a.ActualStart.IsZero() || a.ActualWork.Amount > 0 {
				if cpu := f.assignmentCostPerUse(a, res, assignmentActualStart(a)); cpu != 0 {
					if idx := bucketForInstant(ranges, assignmentActualStart(a)); idx >= 0 {
						out[idx] += cpu
					}
				}
			}
			return out
		}
		return prorateCostByWeights(a.ActualCost, AddFloats(regFn(ranges), otFn(ranges)), cal, assignmentActualStart(a), assignmentActualEnd(f, a, cal), ranges)
	}
}

// AssignmentTimephasedRemainingCost returns the assignment's remaining cost
// per bucket in ranges.
func (f *File) AssignmentTimephasedRemainingCost(a *Assignment, ranges []DateRange) []float64 {
	if a == nil || len(ranges) == 0 {
		return nil
	}
	cal := f.AssignmentCalendar(a)
	res := f.ResourceByID(a.ResourceUniqueID)
	resType := WorkResource
	if res != nil {
		resType = res.Type
	}
	if resType == CostResource {
		return f.assignmentCostResourceRemainingCost(a, cal, res, ranges)
	}
	switch resourceAccrueAt(res) {
	case "Start":
		out := make([]float64, len(ranges))
		if a.RemainingCost != 0 && a.ActualStart.IsZero() && a.ActualWork.Amount == 0 {
			if idx := bucketForInstant(ranges, a.Start); idx >= 0 {
				out[idx] = a.RemainingCost
			}
		}
		return out
	case "End":
		out := make([]float64, len(ranges))
		if a.RemainingCost != 0 {
			if idx := bucketForEnd(ranges, a.Finish); idx >= 0 {
				out[idx] = a.RemainingCost
			}
		}
		return out
	default: // Prorated
		regFn := func(r []DateRange) []float64 { return f.assignmentRemainingRegularWorkHours(a, r) }
		otFn := func(r []DateRange) []float64 { return f.assignmentRemainingOvertimeWorkHours(a, r) }
		if f.assignmentHasCostRates(a, res) {
			out := f.applyCostRateTable(a, res, ranges, regFn, otFn)
			if a.ActualStart.IsZero() && a.ActualWork.Amount == 0 {
				if cpu := f.assignmentCostPerUse(a, res, a.Start); cpu != 0 {
					if idx := bucketForInstant(ranges, a.Start); idx >= 0 {
						out[idx] += cpu
					}
				}
			}
			return out
		}
		remStart := assignmentRemainingStart(a, cal, f.Properties)
		return prorateCostByWeights(a.RemainingCost, AddFloats(regFn(ranges), otFn(ranges)), cal, remStart, a.Finish, ranges)
	}
}

// AssignmentTimephasedCost returns the assignment's total current scheduled
// cost (Actual + Remaining) per bucket in ranges.
func (f *File) AssignmentTimephasedCost(a *Assignment, ranges []DateRange) []float64 {
	if a == nil || len(ranges) == 0 {
		return nil
	}
	return AddFloats(f.AssignmentTimephasedActualCost(a, ranges), f.AssignmentTimephasedRemainingCost(a, ranges))
}

// AssignmentTimephasedBaselineCost returns the assignment's baseline cost
// (baseline 0..10) per bucket in ranges. Uses TimephasedBaselineCost[baseline]
// when stored; otherwise falls back to spreading Baseline.Cost across
// [Baseline.Start, Baseline.Finish] on the baseline calendar.
func (f *File) AssignmentTimephasedBaselineCost(a *Assignment, baseline int, ranges []DateRange) []float64 {
	if a == nil || len(ranges) == 0 {
		return nil
	}
	bcal := f.BaselineCalendar()
	if bcal == nil {
		bcal = f.AssignmentCalendar(a)
	}
	if spans := a.TimephasedBaselineCost[baseline]; len(spans) > 0 {
		return SegmentCost(bcal, spans, ranges)
	}
	b := entityBaseline(a.Baseline, a.Baselines, baseline)
	if b != nil && b.Cost != 0 && !b.Start.IsZero() && !b.Finish.IsZero() {
		return SegmentCost(bcal, []TimephasedCost{{Start: b.Start, Finish: b.Finish, Total: b.Cost}}, ranges)
	}
	return make([]float64, len(ranges))
}

// AssignmentTimephasedLateRemainingCost returns the assignment's remaining
// cost shifted to its parent task's late window.
func (f *File) AssignmentTimephasedLateRemainingCost(a *Assignment, ranges []DateRange) []float64 {
	if a == nil || len(ranges) == 0 {
		return nil
	}
	cal := f.AssignmentCalendar(a)
	res := f.ResourceByID(a.ResourceUniqueID)
	t := f.TaskByID(a.TaskUniqueID)
	lateStart, lateEnd := f.assignmentLateRemainingWindow(a, cal)
	if t == nil || lateEnd.IsZero() {
		return f.AssignmentTimephasedRemainingCost(a, ranges)
	}
	resType := WorkResource
	if res != nil {
		resType = res.Type
	}
	if resType == CostResource {
		switch resourceAccrueAt(res) {
		case "Start":
			out := make([]float64, len(ranges))
			if a.RemainingCost != 0 && a.ActualStart.IsZero() && a.ActualWork.Amount == 0 {
				if idx := bucketForInstant(ranges, lateStart); idx >= 0 {
					out[idx] = a.RemainingCost
				}
			}
			return out
		case "End":
			out := make([]float64, len(ranges))
			if a.RemainingCost != 0 {
				if idx := bucketForEnd(ranges, lateEnd); idx >= 0 {
					out[idx] = a.RemainingCost
				}
			}
			return out
		default:
			if a.RemainingCost == 0 || lateStart.IsZero() || !lateEnd.After(lateStart) {
				return make([]float64, len(ranges))
			}
			return SegmentCost(cal, []TimephasedCost{{Start: lateStart, Finish: lateEnd, Total: a.RemainingCost}}, ranges)
		}
	}
	switch resourceAccrueAt(res) {
	case "Start":
		out := make([]float64, len(ranges))
		if a.RemainingCost != 0 && a.ActualStart.IsZero() && a.ActualWork.Amount == 0 {
			if idx := bucketForInstant(ranges, lateStart); idx >= 0 {
				out[idx] = a.RemainingCost
			}
		}
		return out
	case "End":
		out := make([]float64, len(ranges))
		if a.RemainingCost != 0 {
			if idx := bucketForEnd(ranges, lateEnd); idx >= 0 {
				out[idx] = a.RemainingCost
			}
		}
		return out
	default:
		regFn := func(r []DateRange) []float64 { return f.assignmentLateRemainingWorkHours(a, r) }
		otFn := func(r []DateRange) []float64 { return f.assignmentLateRemainingOvertimeWorkHours(a, r) }
		if f.assignmentHasCostRates(a, res) {
			out := f.applyCostRateTable(a, res, ranges, regFn, otFn)
			if a.ActualStart.IsZero() && a.ActualWork.Amount == 0 {
				if cpu := f.assignmentCostPerUse(a, res, lateStart); cpu != 0 {
					if idx := bucketForInstant(ranges, lateStart); idx >= 0 {
						out[idx] += cpu
					}
				}
			}
			return out
		}
		return prorateCostByWeights(a.RemainingCost, AddFloats(regFn(ranges), otFn(ranges)), cal, lateStart, lateEnd, ranges)
	}
}

// AssignmentTimephasedLateCost returns the assignment's late-schedule cost
// curve (Actual + LateRemaining) per bucket in ranges.
func (f *File) AssignmentTimephasedLateCost(a *Assignment, ranges []DateRange) []float64 {
	if a == nil || len(ranges) == 0 {
		return nil
	}
	return AddFloats(f.AssignmentTimephasedActualCost(a, ranges), f.AssignmentTimephasedLateRemainingCost(a, ranges))
}

// --- Ergonomic Monthly Work Helper for Assignments ---

// AssignmentMonthlyWork returns one MonthlyWork entry per calendar month
// spanning the assignment's full date range (scheduled, actual, baseline, and
// late dates), with planned, remaining, actual, baseline, late, and cumulative
// totals in hours. baseline selects 0 for primary Baseline or 1..10 for
// Baseline1..Baseline10.
func (f *File) AssignmentMonthlyWork(a *Assignment, baseline int) []MonthlyWork {
	if a == nil {
		return nil
	}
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
	expand(a.Start)
	expand(a.Finish)
	expand(a.ActualStart)
	expand(a.ActualFinish)
	if b := entityBaseline(a.Baseline, a.Baselines, baseline); b != nil {
		expand(b.Start)
		expand(b.Finish)
	}
	for _, s := range a.TimephasedWork {
		expand(s.Start)
		expand(s.Finish)
	}
	for _, s := range a.TimephasedActualWork {
		expand(s.Start)
		expand(s.Finish)
	}
	for _, s := range a.TimephasedActualOvertimeWork {
		expand(s.Start)
		expand(s.Finish)
	}
	for _, s := range a.TimephasedBaselineWork[baseline] {
		expand(s.Start)
		expand(s.Finish)
	}
	if t := f.TaskByID(a.TaskUniqueID); t != nil {
		expand(t.LateStart)
		expand(t.LateFinish)
	}
	if minT.IsZero() {
		return nil
	}
	return f.AssignmentMonthlyWorkInRange(a, baseline, CalendarMonths(minT, maxT))
}

// AssignmentMonthlyWorkInRange computes MonthlyWork for an assignment aligned
// to the caller-supplied calendar-month DateRange buckets (for example,
// f.ProjectMonths()).
func (f *File) AssignmentMonthlyWorkInRange(a *Assignment, baseline int, months []DateRange) []MonthlyWork {
	if a == nil || len(months) == 0 {
		return nil
	}
	act := f.assignmentActualWorkHours(a, months)
	rem := f.assignmentRemainingWorkHours(a, months)
	bl := f.assignmentBaselineWorkHours(a, baseline, months)
	lateRem := f.assignmentLateRemainingWorkHours(a, months)

	out := make([]MonthlyWork, len(months))
	var cumP, cumA, cumB, cumL float64
	for i, m := range months {
		planned := act[i] + rem[i]
		late := act[i] + lateRem[i]
		cumP += planned
		cumA += act[i]
		cumB += bl[i]
		cumL += late
		out[i] = MonthlyWork{
			Month:              m.Start,
			Planned:            planned,
			Remaining:          rem[i],
			Actual:             act[i],
			Baseline:           bl[i],
			Late:               late,
			CumulativePlanned:  cumP,
			CumulativeActual:   cumA,
			CumulativeBaseline: cumB,
			CumulativeLate:     cumL,
		}
	}
	return out
}

// --- Task-level timephased helpers (Work, Cost, Duration) ---

// TaskTimephasedActualWork returns actual work per bucket for task t
// (rolling up active descendants for summary tasks).
func (f *File) TaskTimephasedActualWork(t *Task, ranges []DateRange, targetUnits TimeUnit) []Duration {
	if t == nil || len(ranges) == 0 {
		return nil
	}
	return hoursToDurations(f.taskWorkSeries(t, ranges, func(leaf *Task) []float64 {
		return f.leafTaskActualWorkHours(leaf, ranges)
	}), targetUnits, f.Properties)
}

// TaskTimephasedRemainingWork returns remaining work per bucket for task t.
func (f *File) TaskTimephasedRemainingWork(t *Task, ranges []DateRange, targetUnits TimeUnit) []Duration {
	if t == nil || len(ranges) == 0 {
		return nil
	}
	return hoursToDurations(f.taskWorkSeries(t, ranges, func(leaf *Task) []float64 {
		return f.leafTaskRemainingWorkHours(leaf, ranges)
	}), targetUnits, f.Properties)
}

// TaskTimephasedWork returns total current work (Actual + Remaining) per
// bucket for task t.
func (f *File) TaskTimephasedWork(t *Task, ranges []DateRange, targetUnits TimeUnit) []Duration {
	if t == nil || len(ranges) == 0 {
		return nil
	}
	act := f.taskWorkSeries(t, ranges, func(leaf *Task) []float64 { return f.leafTaskActualWorkHours(leaf, ranges) })
	rem := f.taskWorkSeries(t, ranges, func(leaf *Task) []float64 { return f.leafTaskRemainingWorkHours(leaf, ranges) })
	return hoursToDurations(AddFloats(act, rem), targetUnits, f.Properties)
}

// TaskTimephasedBaselineWork returns baseline work (baseline 0..10) per bucket
// for task t. Uses assignment timephased baselines first, falling back to
// task-level TimephasedBaselineWork[baseline] and then task Baseline.Work
// over [Baseline.Start, Baseline.Finish].
func (f *File) TaskTimephasedBaselineWork(t *Task, baseline int, ranges []DateRange, targetUnits TimeUnit) []Duration {
	if t == nil || len(ranges) == 0 {
		return nil
	}
	return hoursToDurations(f.taskWorkSeries(t, ranges, func(leaf *Task) []float64 {
		return f.leafTaskBaselineWorkHours(leaf, baseline, ranges)
	}), targetUnits, f.Properties)
}

// TaskTimephasedLateWork returns late-schedule work (Actual + LateRemaining)
// per bucket for task t.
func (f *File) TaskTimephasedLateWork(t *Task, ranges []DateRange, targetUnits TimeUnit) []Duration {
	if t == nil || len(ranges) == 0 {
		return nil
	}
	act := f.taskWorkSeries(t, ranges, func(leaf *Task) []float64 { return f.leafTaskActualWorkHours(leaf, ranges) })
	lateRem := f.taskWorkSeries(t, ranges, func(leaf *Task) []float64 { return f.leafTaskLateRemainingWorkHours(leaf, ranges) })
	return hoursToDurations(AddFloats(act, lateRem), targetUnits, f.Properties)
}

// TaskTimephasedActualCost returns actual cost per bucket for task t (including
// assignments and task fixed cost).
func (f *File) TaskTimephasedActualCost(t *Task, ranges []DateRange) []float64 {
	if t == nil || len(ranges) == 0 {
		return nil
	}
	return f.taskWorkSeries(t, ranges, func(leaf *Task) []float64 {
		return f.leafTaskActualCost(leaf, ranges)
	})
}

// TaskTimephasedRemainingCost returns remaining cost per bucket for task t.
func (f *File) TaskTimephasedRemainingCost(t *Task, ranges []DateRange) []float64 {
	if t == nil || len(ranges) == 0 {
		return nil
	}
	return f.taskWorkSeries(t, ranges, func(leaf *Task) []float64 {
		return f.leafTaskRemainingCost(leaf, ranges)
	})
}

// TaskTimephasedCost returns total current cost (Actual + Remaining) per
// bucket for task t.
func (f *File) TaskTimephasedCost(t *Task, ranges []DateRange) []float64 {
	if t == nil || len(ranges) == 0 {
		return nil
	}
	return AddFloats(f.TaskTimephasedActualCost(t, ranges), f.TaskTimephasedRemainingCost(t, ranges))
}

// TaskTimephasedBaselineCost returns baseline cost (baseline 0..10) per bucket
// for task t.
func (f *File) TaskTimephasedBaselineCost(t *Task, baseline int, ranges []DateRange) []float64 {
	if t == nil || len(ranges) == 0 {
		return nil
	}
	return f.taskWorkSeries(t, ranges, func(leaf *Task) []float64 {
		return f.leafTaskBaselineCost(leaf, baseline, ranges)
	})
}

// TaskTimephasedLateCost returns late-schedule cost (Actual + LateRemaining)
// per bucket for task t.
func (f *File) TaskTimephasedLateCost(t *Task, ranges []DateRange) []float64 {
	if t == nil || len(ranges) == 0 {
		return nil
	}
	act := f.taskWorkSeries(t, ranges, func(leaf *Task) []float64 { return f.leafTaskActualCost(leaf, ranges) })
	lateRem := f.taskWorkSeries(t, ranges, func(leaf *Task) []float64 { return f.leafTaskLateRemainingCost(leaf, ranges) })
	return AddFloats(act, lateRem)
}

// TaskTimephasedDuration returns working duration (Actual + Remaining) per
// bucket for task t in targetUnits, providing consistent calendar-aware
// duration weighting alongside work and cost weighting.
func (f *File) TaskTimephasedDuration(t *Task, ranges []DateRange, targetUnits TimeUnit) []Duration {
	if t == nil || len(ranges) == 0 {
		return nil
	}
	act := f.taskWorkSeries(t, ranges, func(leaf *Task) []float64 { return f.leafTaskActualDurationHours(leaf, ranges) })
	rem := f.taskWorkSeries(t, ranges, func(leaf *Task) []float64 { return f.leafTaskRemainingDurationHours(leaf, ranges) })
	return hoursToDurations(AddFloats(act, rem), targetUnits, f.Properties)
}

// TaskTimephasedActualDuration returns actual working duration per bucket for
// task t in targetUnits.
func (f *File) TaskTimephasedActualDuration(t *Task, ranges []DateRange, targetUnits TimeUnit) []Duration {
	if t == nil || len(ranges) == 0 {
		return nil
	}
	return hoursToDurations(f.taskWorkSeries(t, ranges, func(leaf *Task) []float64 {
		return f.leafTaskActualDurationHours(leaf, ranges)
	}), targetUnits, f.Properties)
}

// TaskTimephasedRemainingDuration returns remaining working duration per bucket
// for task t in targetUnits.
func (f *File) TaskTimephasedRemainingDuration(t *Task, ranges []DateRange, targetUnits TimeUnit) []Duration {
	if t == nil || len(ranges) == 0 {
		return nil
	}
	return hoursToDurations(f.taskWorkSeries(t, ranges, func(leaf *Task) []float64 {
		return f.leafTaskRemainingDurationHours(leaf, ranges)
	}), targetUnits, f.Properties)
}

// TaskTimephasedBaselineDuration returns baseline working duration (baseline
// 0..10) per bucket for task t in targetUnits.
func (f *File) TaskTimephasedBaselineDuration(t *Task, baseline int, ranges []DateRange, targetUnits TimeUnit) []Duration {
	if t == nil || len(ranges) == 0 {
		return nil
	}
	return hoursToDurations(f.taskWorkSeries(t, ranges, func(leaf *Task) []float64 {
		return f.leafTaskBaselineDurationHours(leaf, baseline, ranges)
	}), targetUnits, f.Properties)
}

// TaskTimephasedLateDuration returns late-schedule duration (Actual +
// LateRemaining) per bucket for task t in targetUnits.
func (f *File) TaskTimephasedLateDuration(t *Task, ranges []DateRange, targetUnits TimeUnit) []Duration {
	if t == nil || len(ranges) == 0 {
		return nil
	}
	act := f.taskWorkSeries(t, ranges, func(leaf *Task) []float64 { return f.leafTaskActualDurationHours(leaf, ranges) })
	lateRem := f.taskWorkSeries(t, ranges, func(leaf *Task) []float64 { return f.leafTaskLateRemainingDurationHours(leaf, ranges) })
	return hoursToDurations(AddFloats(act, lateRem), targetUnits, f.Properties)
}

// --- Project-wide S-Curve Builder ---

// SCurve builds incremental and cumulative Baseline, Planned (Early), Actual,
// Remaining, and Late curves across the project (or a filtered subset of leaf
// tasks) using consistent Work (hours), Cost (currency), or Duration (working
// hours) weighting.
func (f *File) SCurve(opts SCurveOptions) []SCurvePoint {
	ranges := opts.Ranges
	if len(ranges) == 0 {
		units := opts.Units
		if units == 0 {
			units = TimescaleMonths
		}
		weekStart := time.Monday
		if f.Properties != nil {
			weekStart = f.Properties.WeekStartDay
		}
		span := f.ProjectDateRange()
		if span.Start.IsZero() {
			return nil
		}
		ranges = CreateTimescale(span.Start, span.End, units, weekStart)
	}
	n := len(ranges)
	if n == 0 {
		return nil
	}

	// Index assignments by task once so project-wide S-curve aggregation is O(T + A).
	assnsByTask := make(map[int][]*Assignment, len(f.Tasks))
	for _, a := range f.Assignments {
		assnsByTask[a.TaskUniqueID] = append(assnsByTask[a.TaskUniqueID], a)
	}

	act := make([]float64, n)
	rem := make([]float64, n)
	bl := make([]float64, n)
	lateRem := make([]float64, n)

	addInto := func(dst, src []float64) {
		for i := 0; i < len(dst) && i < len(src); i++ {
			dst[i] += src[i]
		}
	}

	for _, t := range f.Tasks {
		if t.Inactive || t.Summary {
			continue
		}
		if opts.TaskFilter != nil && !opts.TaskFilter(t) {
			continue
		}
		assns := assnsByTask[t.UniqueID]
		switch opts.Weight {
		case WeightCost:
			addInto(act, f.leafTaskActualCostWithAssns(t, assns, ranges))
			addInto(rem, f.leafTaskRemainingCostWithAssns(t, assns, ranges))
			addInto(bl, f.leafTaskBaselineCostWithAssns(t, assns, opts.Baseline, ranges))
			addInto(lateRem, f.leafTaskLateRemainingCostWithAssns(t, assns, ranges))
		case WeightDuration:
			addInto(act, f.leafTaskActualDurationHours(t, ranges))
			addInto(rem, f.leafTaskRemainingDurationHours(t, ranges))
			addInto(bl, f.leafTaskBaselineDurationHours(t, opts.Baseline, ranges))
			addInto(lateRem, f.leafTaskLateRemainingDurationHours(t, ranges))
		default: // WeightWork
			addInto(act, f.leafTaskActualWorkHoursWithAssns(t, assns, ranges))
			addInto(rem, f.leafTaskRemainingWorkHoursWithAssns(t, assns, ranges))
			addInto(bl, f.leafTaskBaselineWorkHoursWithAssns(t, assns, opts.Baseline, ranges))
			addInto(lateRem, f.leafTaskLateRemainingWorkHoursWithAssns(t, assns, ranges))
		}
	}

	points := make([]SCurvePoint, n)
	var cumP, cumA, cumB, cumL float64
	for i, r := range ranges {
		planned := act[i] + rem[i]
		late := act[i] + lateRem[i]
		cumP += planned
		cumA += act[i]
		cumB += bl[i]
		cumL += late
		points[i] = SCurvePoint{
			Start:              r.Start,
			End:                r.End,
			Planned:            planned,
			Remaining:          rem[i],
			Actual:             act[i],
			Baseline:           bl[i],
			Late:               late,
			LateRemaining:      lateRem[i],
			CumulativePlanned:  cumP,
			CumulativeActual:   cumA,
			CumulativeBaseline: cumB,
			CumulativeLate:     cumL,
		}
	}
	return points
}

// --- Internal helpers ---

func hoursToDurations(hours []float64, targetUnits TimeUnit, props *Properties) []Duration {
	out := make([]Duration, len(hours))
	for i, h := range hours {
		if h == 0 {
			out[i] = Duration{Units: targetUnits}
		} else {
			out[i] = Duration{Amount: h, Units: Hours}.Convert(targetUnits, props)
		}
	}
	return out
}

func entityBaseline(primary *Baseline, numbered map[int]*Baseline, index int) *Baseline {
	if index == 0 {
		return primary
	}
	return numbered[index]
}

func (f *File) assignmentActualRegularWorkHours(a *Assignment, ranges []DateRange) []float64 {
	cal := f.AssignmentCalendar(a)
	if len(a.TimephasedActualWork) > 0 {
		return segmentWorkHours(cal, a.TimephasedActualWork, ranges, f.Properties)
	}
	regHours := a.ActualWork.Hours(f.Properties) - a.ActualOvertimeWork.Hours(f.Properties)
	if regHours <= 0 {
		return make([]float64, len(ranges))
	}
	start := assignmentActualStart(a)
	end := assignmentActualEnd(f, a, cal)
	if start.IsZero() || end.IsZero() {
		return make([]float64, len(ranges))
	}
	return segmentWorkHours(cal, []TimephasedWork{{
		Start: start, Finish: end, Total: Duration{Amount: regHours, Units: Hours},
	}}, ranges, f.Properties)
}

func (f *File) assignmentActualOvertimeWorkHours(a *Assignment, ranges []DateRange) []float64 {
	cal := f.AssignmentCalendar(a)
	if len(a.TimephasedActualOvertimeWork) > 0 {
		return segmentWorkHours(cal, a.TimephasedActualOvertimeWork, ranges, f.Properties)
	}
	otHours := a.ActualOvertimeWork.Hours(f.Properties)
	if otHours <= 0 {
		return make([]float64, len(ranges))
	}
	start := assignmentActualStart(a)
	end := assignmentActualEnd(f, a, cal)
	if start.IsZero() || end.IsZero() {
		return make([]float64, len(ranges))
	}
	return segmentWorkHours(cal, []TimephasedWork{{
		Start: start, Finish: end, Total: Duration{Amount: otHours, Units: Hours},
	}}, ranges, f.Properties)
}

func (f *File) assignmentActualWorkHours(a *Assignment, ranges []DateRange) []float64 {
	return AddFloats(f.assignmentActualRegularWorkHours(a, ranges), f.assignmentActualOvertimeWorkHours(a, ranges))
}

func (f *File) assignmentRemainingRegularWorkHours(a *Assignment, ranges []DateRange) []float64 {
	cal := f.AssignmentCalendar(a)
	if len(a.TimephasedWork) > 0 {
		return segmentWorkHours(cal, a.TimephasedWork, ranges, f.Properties)
	}
	if !a.ActualFinish.IsZero() {
		return make([]float64, len(ranges))
	}
	remOT := a.OvertimeWork.Hours(f.Properties) - a.ActualOvertimeWork.Hours(f.Properties)
	if remOT < 0 {
		remOT = 0
	}
	remHours := a.RemainingWork.Hours(f.Properties) - remOT
	if remHours <= 0 {
		return make([]float64, len(ranges))
	}
	start := assignmentRemainingStart(a, cal, f.Properties)
	if start.IsZero() || a.Finish.IsZero() {
		return make([]float64, len(ranges))
	}
	return segmentWorkHours(cal, []TimephasedWork{{
		Start: start, Finish: a.Finish, Total: Duration{Amount: remHours, Units: Hours},
	}}, ranges, f.Properties)
}

func (f *File) assignmentRemainingOvertimeWorkHours(a *Assignment, ranges []DateRange) []float64 {
	if !a.ActualFinish.IsZero() {
		return make([]float64, len(ranges))
	}
	remOT := a.OvertimeWork.Hours(f.Properties) - a.ActualOvertimeWork.Hours(f.Properties)
	if remOT <= 0 {
		return make([]float64, len(ranges))
	}
	cal := f.AssignmentCalendar(a)
	start := assignmentRemainingStart(a, cal, f.Properties)
	if start.IsZero() || a.Finish.IsZero() {
		return make([]float64, len(ranges))
	}
	return segmentWorkHours(cal, []TimephasedWork{{
		Start: start, Finish: a.Finish, Total: Duration{Amount: remOT, Units: Hours},
	}}, ranges, f.Properties)
}

func (f *File) assignmentRemainingWorkHours(a *Assignment, ranges []DateRange) []float64 {
	return AddFloats(f.assignmentRemainingRegularWorkHours(a, ranges), f.assignmentRemainingOvertimeWorkHours(a, ranges))
}

func (f *File) assignmentLateRemainingOvertimeWorkHours(a *Assignment, ranges []DateRange) []float64 {
	if !a.ActualFinish.IsZero() {
		return make([]float64, len(ranges))
	}
	remOT := a.OvertimeWork.Hours(f.Properties) - a.ActualOvertimeWork.Hours(f.Properties)
	if remOT <= 0 {
		return make([]float64, len(ranges))
	}
	cal := f.AssignmentCalendar(a)
	lateStart, lateEnd := f.assignmentLateRemainingWindow(a, cal)
	if lateStart.IsZero() || lateEnd.IsZero() {
		return make([]float64, len(ranges))
	}
	return segmentWorkHours(cal, []TimephasedWork{{
		Start: lateStart, Finish: lateEnd, Total: Duration{Amount: remOT, Units: Hours},
	}}, ranges, f.Properties)
}

func (f *File) assignmentBaselineWorkHours(a *Assignment, baseline int, ranges []DateRange) []float64 {
	bcal := f.BaselineCalendar()
	if bcal == nil {
		bcal = f.AssignmentCalendar(a)
	}
	if spans := a.TimephasedBaselineWork[baseline]; len(spans) > 0 {
		return segmentWorkHours(bcal, spans, ranges, f.Properties)
	}
	b := entityBaseline(a.Baseline, a.Baselines, baseline)
	if b != nil && b.Work.Amount > 0 && !b.Start.IsZero() && !b.Finish.IsZero() {
		return segmentWorkHours(bcal, []TimephasedWork{{
			Start: b.Start, Finish: b.Finish, Total: b.Work,
		}}, ranges, f.Properties)
	}
	return make([]float64, len(ranges))
}

func (f *File) assignmentLateRemainingWindow(a *Assignment, cal *Calendar) (time.Time, time.Time) {
	t := f.TaskByID(a.TaskUniqueID)
	if t == nil || t.LateFinish.IsZero() {
		return assignmentRemainingStart(a, cal, f.Properties), a.Finish
	}
	lateEnd := t.LateFinish
	if a.ActualWork.Amount == 0 && a.ActualStart.IsZero() {
		lateStart := t.LateStart
		if lateStart.IsZero() || lateEnd.Before(lateStart) {
			lateStart = a.Start
		}
		return lateStart, lateEnd
	}
	remStart := assignmentRemainingStart(a, cal, f.Properties)
	if !a.Finish.IsZero() && lateEnd.Equal(a.Finish) {
		return remStart, lateEnd
	}
	var remSpanMin float64
	if cal != nil && !remStart.IsZero() && !a.Finish.IsZero() && a.Finish.After(remStart) {
		remSpanMin = cal.WorkMinutesBetween(remStart, a.Finish)
	}
	if remSpanMin <= 0 {
		remSpanMin = t.RemainingDuration.Minutes(f.Properties)
	}
	var lateStart time.Time
	if cal != nil && remSpanMin > 0 {
		lateStart = cal.RetreatByWork(lateEnd, remSpanMin)
	} else {
		lateStart = t.LateStart
	}
	if lateStart.IsZero() || lateEnd.Before(lateStart) {
		lateStart = remStart
	}
	return lateStart, lateEnd
}

func (f *File) assignmentLateRemainingWorkHours(a *Assignment, ranges []DateRange) []float64 {
	cal := f.AssignmentCalendar(a)
	if !a.ActualFinish.IsZero() {
		return make([]float64, len(ranges))
	}
	var totalRem float64
	if len(a.TimephasedWork) > 0 {
		for _, s := range a.TimephasedWork {
			totalRem += s.Total.Hours(f.Properties)
		}
	} else {
		totalRem = a.RemainingWork.Hours(f.Properties)
	}
	if totalRem <= 0 {
		return make([]float64, len(ranges))
	}
	lateStart, lateEnd := f.assignmentLateRemainingWindow(a, cal)
	remStart := assignmentRemainingStart(a, cal, f.Properties)
	// When late window matches the current remaining window, preserve any exact
	// contours stored in TimephasedWork.
	if len(a.TimephasedWork) > 0 && lateStart.Equal(remStart) && lateEnd.Equal(a.Finish) {
		return segmentWorkHours(cal, a.TimephasedWork, ranges, f.Properties)
	}
	// If contoured spans exist and the late window has the same working length,
	// shift each span's working-time offset from lateStart to preserve contour.
	if len(a.TimephasedWork) > 1 && cal != nil && !remStart.IsZero() && !a.Finish.IsZero() && !lateStart.IsZero() && !lateEnd.IsZero() {
		origMin := cal.WorkMinutesBetween(remStart, a.Finish)
		lateMin := cal.WorkMinutesBetween(lateStart, lateEnd)
		if origMin > 0 && absFloat(origMin-lateMin) < 1.0 {
			shifted := make([]TimephasedWork, 0, len(a.TimephasedWork))
			for _, sp := range a.TimephasedWork {
				offS := cal.WorkMinutesBetween(remStart, sp.Start)
				durS := cal.WorkMinutesBetween(sp.Start, sp.Finish)
				ns := cal.AdvanceByWork(lateStart, offS)
				ne := cal.AdvanceByWork(ns, durS)
				if ne.After(lateEnd) {
					ne = lateEnd
				}
				shifted = append(shifted, TimephasedWork{
					Start: ns, Finish: ne, Total: sp.Total, PerHour: sp.PerHour,
				})
			}
			return segmentWorkHours(cal, shifted, ranges, f.Properties)
		}
	}
	if lateStart.IsZero() || lateEnd.IsZero() {
		return make([]float64, len(ranges))
	}
	return segmentWorkHours(cal, []TimephasedWork{{
		Start: lateStart, Finish: lateEnd, Total: Duration{Amount: totalRem, Units: Hours},
	}}, ranges, f.Properties)
}

func assignmentActualStart(a *Assignment) time.Time {
	if !a.ActualStart.IsZero() {
		return a.ActualStart
	}
	return a.Start
}

func assignmentActualEnd(f *File, a *Assignment, cal *Calendar) time.Time {
	if !a.ActualFinish.IsZero() {
		return a.ActualFinish
	}
	if !a.Stop.IsZero() {
		return a.Stop
	}
	start := assignmentActualStart(a)
	if cal != nil && !start.IsZero() && a.ActualWork.Amount > 0 {
		elapsed := a.ActualWork.Minutes(f.Properties)
		if a.Units > 0 && a.Units != 100 {
			elapsed = elapsed * 100 / a.Units
		}
		if elapsed > 0 {
			end := cal.AdvanceByWork(start, elapsed)
			if !a.Finish.IsZero() && end.After(a.Finish) {
				return a.Finish
			}
			return end
		}
	}
	return a.Finish
}

func assignmentRemainingStart(a *Assignment, cal *Calendar, props *Properties) time.Time {
	if a.ActualStart.IsZero() && a.ActualWork.Amount == 0 {
		return a.Start
	}
	if !a.Resume.IsZero() && (a.Finish.IsZero() || !a.Finish.Before(a.Resume)) {
		return a.Resume
	}
	if !a.Stop.IsZero() && cal != nil {
		return cal.NextWorkStart(a.Stop)
	}
	if !a.ActualStart.IsZero() && a.ActualWork.Amount > 0 && cal != nil {
		elapsed := a.ActualWork.Minutes(props)
		if a.Units > 0 && a.Units != 100 {
			elapsed = elapsed * 100 / a.Units
		}
		return cal.NextWorkStart(cal.AdvanceByWork(a.ActualStart, elapsed))
	}
	return a.Start
}

func resourceAccrueAt(r *Resource) string {
	if r == nil || r.AccrueAt == "" {
		return "Prorated"
	}
	return r.AccrueAt
}

func (f *File) assignmentCostRateEntries(a *Assignment, r *Resource) []CostRateTableEntry {
	if r == nil {
		return nil
	}
	idx := a.CostRateTable
	if idx < 0 || idx >= len(r.CostRateTables) {
		idx = 0
	}
	entries := r.CostRateTables[idx]
	if len(entries) == 0 && idx == 0 && (r.StandardRate != 0 || r.OvertimeRate != 0 || r.CostPerUse != 0) {
		return []CostRateTableEntry{{
			StandardRate:      r.StandardRate,
			StandardRateUnits: r.StandardRateUnits,
			OvertimeRate:      r.OvertimeRate,
			OvertimeRateUnits: r.OvertimeRateUnits,
			CostPerUse:        r.CostPerUse,
		}}
	}
	return entries
}

func (f *File) assignmentHasCostRates(a *Assignment, r *Resource) bool {
	for _, e := range f.assignmentCostRateEntries(a, r) {
		if e.StandardRate != 0 || e.OvertimeRate != 0 {
			return true
		}
	}
	return false
}

func (f *File) assignmentCostPerUse(a *Assignment, r *Resource, at time.Time) float64 {
	entries := f.assignmentCostRateEntries(a, r)
	var cpu float64
	if e, ok := costRateAt(entries, at); ok && e.CostPerUse != 0 {
		cpu = e.CostPerUse
	} else if r != nil {
		cpu = r.CostPerUse
	}
	if cpu == 0 {
		return 0
	}
	if (r == nil || r.Type == WorkResource) && a.Units > 0 && a.Units != 100 {
		cpu = cpu * a.Units / 100
	}
	return cpu
}

func ratePerHour(amount float64, units TimeUnit, props *Properties) float64 {
	if amount == 0 {
		return 0
	}
	min := minutesPerUnit(units, props)
	if min <= 0 {
		return amount
	}
	return amount * 60.0 / min
}

func costRateAt(entries []CostRateTableEntry, t time.Time) (CostRateTableEntry, bool) {
	if len(entries) == 0 {
		return CostRateTableEntry{}, false
	}
	for _, e := range entries {
		afterStart := e.Start.IsZero() || !t.Before(e.Start)
		beforeEnd := e.End.IsZero() || !t.After(e.End)
		if afterStart && beforeEnd {
			return e, true
		}
	}
	return entries[len(entries)-1], true
}

// applyCostRateTable converts per-bucket regular and overtime work hours into
// currency cost using the assignment's cost rate table, re-segmenting any
// bucket that crosses a rate-table effective-date transition so each sub-period
// gets its exact work hours multiplied by the rate in force during that period.
func (f *File) applyCostRateTable(a *Assignment, r *Resource, ranges []DateRange, regFn, otFn func([]DateRange) []float64) []float64 {
	entries := f.assignmentCostRateEntries(a, r)
	out := make([]float64, len(ranges))
	if len(entries) == 0 {
		return out
	}
	var regHours, otHours []float64
	if regFn != nil {
		regHours = regFn(ranges)
	}
	if otFn != nil {
		otHours = otFn(ranges)
	}

	var transitions []time.Time
	for i := 1; i < len(entries); i++ {
		if !entries[i].Start.IsZero() {
			transitions = append(transitions, entries[i].Start)
		}
	}

	for i, rng := range ranges {
		var rh, oh float64
		if i < len(regHours) {
			rh = regHours[i]
		}
		if i < len(otHours) {
			oh = otHours[i]
		}
		if rh == 0 && oh == 0 {
			continue
		}

		var splits []time.Time
		for _, tr := range transitions {
			if tr.After(rng.Start) && tr.Before(rng.End) {
				splits = append(splits, tr)
			}
		}

		if len(splits) == 0 {
			if e, ok := costRateAt(entries, rng.Start); ok {
				out[i] = rh*ratePerHour(e.StandardRate, e.StandardRateUnits, f.Properties) +
					oh*ratePerHour(e.OvertimeRate, e.OvertimeRateUnits, f.Properties)
			}
			continue
		}

		subRanges := make([]DateRange, 0, len(splits)+1)
		cur := rng.Start
		for _, tr := range splits {
			subRanges = append(subRanges, DateRange{Start: cur, End: tr})
			cur = tr
		}
		subRanges = append(subRanges, DateRange{Start: cur, End: rng.End})

		var subReg, subOT []float64
		if regFn != nil {
			subReg = regFn(subRanges)
		}
		if otFn != nil {
			subOT = otFn(subRanges)
		}
		var cost float64
		for j, sr := range subRanges {
			var srh, soh float64
			if j < len(subReg) {
				srh = subReg[j]
			}
			if j < len(subOT) {
				soh = subOT[j]
			}
			if srh == 0 && soh == 0 {
				continue
			}
			if e, ok := costRateAt(entries, sr.Start); ok {
				cost += srh*ratePerHour(e.StandardRate, e.StandardRateUnits, f.Properties) +
					soh*ratePerHour(e.OvertimeRate, e.OvertimeRateUnits, f.Properties)
			}
		}
		out[i] = cost
	}
	return out
}

func prorateCostByWeights(totalCost float64, weights []float64, cal *Calendar, start, end time.Time, ranges []DateRange) []float64 {
	out := make([]float64, len(ranges))
	if totalCost == 0 {
		return out
	}
	var sumW float64
	for _, w := range weights {
		sumW += w
	}
	if sumW > 0 {
		for i, w := range weights {
			if w != 0 {
				out[i] = totalCost * (w / sumW)
			}
		}
		return out
	}
	if !start.IsZero() && !end.IsZero() {
		return SegmentCost(cal, []TimephasedCost{{Start: start, Finish: end, Total: totalCost}}, ranges)
	}
	return out
}

func (f *File) assignmentCostResourceActualCost(a *Assignment, cal *Calendar, r *Resource, ranges []DateRange) []float64 {
	out := make([]float64, len(ranges))
	if a.ActualCost == 0 {
		return out
	}
	switch resourceAccrueAt(r) {
	case "Start":
		if idx := bucketForInstant(ranges, assignmentActualStart(a)); idx >= 0 {
			out[idx] = a.ActualCost
		}
		return out
	case "End":
		end := a.ActualFinish
		if end.IsZero() {
			end = a.Finish
		}
		if idx := bucketForEnd(ranges, end); idx >= 0 {
			out[idx] = a.ActualCost
		}
		return out
	default:
		start := assignmentActualStart(a)
		end := assignmentActualEnd(f, a, cal)
		if start.IsZero() || end.IsZero() {
			return out
		}
		return SegmentCost(cal, []TimephasedCost{{Start: start, Finish: end, Total: a.ActualCost}}, ranges)
	}
}

func (f *File) assignmentCostResourceRemainingCost(a *Assignment, cal *Calendar, r *Resource, ranges []DateRange) []float64 {
	out := make([]float64, len(ranges))
	if a.RemainingCost == 0 {
		return out
	}
	switch resourceAccrueAt(r) {
	case "Start":
		if a.ActualStart.IsZero() && a.ActualCost == 0 {
			if idx := bucketForInstant(ranges, a.Start); idx >= 0 {
				out[idx] = a.RemainingCost
			}
		}
		return out
	case "End":
		if idx := bucketForEnd(ranges, a.Finish); idx >= 0 {
			out[idx] = a.RemainingCost
		}
		return out
	default:
		start := assignmentRemainingStart(a, cal, f.Properties)
		if start.IsZero() || a.Finish.IsZero() {
			return out
		}
		return SegmentCost(cal, []TimephasedCost{{Start: start, Finish: a.Finish, Total: a.RemainingCost}}, ranges)
	}
}

// --- Task aggregation helpers ---

func (f *File) taskWorkSeries(t *Task, ranges []DateRange, leafFn func(*Task) []float64) []float64 {
	n := len(ranges)
	out := make([]float64, n)
	if t.Inactive {
		return out
	}
	if !t.Summary {
		return leafFn(t)
	}
	// Summary task: roll up all active non-summary descendants.
	children := make(map[int][]*Task)
	for _, candidate := range f.Tasks {
		if candidate.Inactive {
			continue
		}
		children[candidate.ParentUniqueID] = append(children[candidate.ParentUniqueID], candidate)
	}
	visited := make(map[int]bool)
	var walk func(uid int)
	walk = func(uid int) {
		if visited[uid] {
			return
		}
		visited[uid] = true
		for _, ch := range children[uid] {
			if ch.Summary {
				walk(ch.UniqueID)
			} else {
				vals := leafFn(ch)
				for i := 0; i < n && i < len(vals); i++ {
					out[i] += vals[i]
				}
			}
		}
	}
	walk(t.UniqueID)
	return out
}

func (f *File) leafTaskActualWorkHours(t *Task, ranges []DateRange) []float64 {
	return f.leafTaskActualWorkHoursWithAssns(t, f.TaskAssignments(t.UniqueID), ranges)
}

func (f *File) leafTaskActualWorkHoursWithAssns(t *Task, assns []*Assignment, ranges []DateRange) []float64 {
	n := len(ranges)
	if len(assns) > 0 {
		out := make([]float64, n)
		for _, a := range assns {
			vals := f.assignmentActualWorkHours(a, ranges)
			for i := range out {
				out[i] += vals[i]
			}
		}
		return out
	}
	actHours := t.ActualWork.Hours(f.Properties)
	if actHours <= 0 {
		return make([]float64, n)
	}
	cal := f.TaskCalendar(t)
	start, end := taskActualWindow(t, cal, f.Properties)
	if start.IsZero() || end.IsZero() {
		return make([]float64, n)
	}
	return segmentWorkHours(cal, []TimephasedWork{{
		Start: start, Finish: end, Total: Duration{Amount: actHours, Units: Hours},
	}}, ranges, f.Properties)
}

func (f *File) leafTaskRemainingWorkHours(t *Task, ranges []DateRange) []float64 {
	return f.leafTaskRemainingWorkHoursWithAssns(t, f.TaskAssignments(t.UniqueID), ranges)
}

func (f *File) leafTaskRemainingWorkHoursWithAssns(t *Task, assns []*Assignment, ranges []DateRange) []float64 {
	n := len(ranges)
	if len(assns) > 0 {
		out := make([]float64, n)
		for _, a := range assns {
			vals := f.assignmentRemainingWorkHours(a, ranges)
			for i := range out {
				out[i] += vals[i]
			}
		}
		return out
	}
	remHours := t.RemainingWork.Hours(f.Properties)
	if remHours <= 0 {
		return make([]float64, n)
	}
	cal := f.TaskCalendar(t)
	start, end := taskRemainingWindow(t, cal, f.Properties)
	if start.IsZero() || end.IsZero() {
		return make([]float64, n)
	}
	return segmentWorkHours(cal, []TimephasedWork{{
		Start: start, Finish: end, Total: Duration{Amount: remHours, Units: Hours},
	}}, ranges, f.Properties)
}

func (f *File) leafTaskBaselineWorkHours(t *Task, baseline int, ranges []DateRange) []float64 {
	return f.leafTaskBaselineWorkHoursWithAssns(t, f.TaskAssignments(t.UniqueID), baseline, ranges)
}

func (f *File) leafTaskBaselineWorkHoursWithAssns(t *Task, assns []*Assignment, baseline int, ranges []DateRange) []float64 {
	n := len(ranges)
	if len(assns) > 0 {
		out := make([]float64, n)
		var sum float64
		for _, a := range assns {
			vals := f.assignmentBaselineWorkHours(a, baseline, ranges)
			for i, v := range vals {
				out[i] += v
				sum += v
			}
		}
		if sum != 0 {
			return out
		}
	}
	bcal := f.BaselineCalendar()
	if bcal == nil {
		bcal = f.TaskCalendar(t)
	}
	if spans := t.TimephasedBaselineWork[baseline]; len(spans) > 0 {
		return segmentWorkHours(bcal, spans, ranges, f.Properties)
	}
	b := entityBaseline(t.Baseline, t.Baselines, baseline)
	if b != nil && b.Work.Amount > 0 && !b.Start.IsZero() && !b.Finish.IsZero() {
		return segmentWorkHours(bcal, []TimephasedWork{{
			Start: b.Start, Finish: b.Finish, Total: b.Work,
		}}, ranges, f.Properties)
	}
	return make([]float64, n)
}

func (f *File) leafTaskLateRemainingWorkHours(t *Task, ranges []DateRange) []float64 {
	return f.leafTaskLateRemainingWorkHoursWithAssns(t, f.TaskAssignments(t.UniqueID), ranges)
}

func (f *File) leafTaskLateRemainingWorkHoursWithAssns(t *Task, assns []*Assignment, ranges []DateRange) []float64 {
	n := len(ranges)
	if len(assns) > 0 {
		out := make([]float64, n)
		for _, a := range assns {
			vals := f.assignmentLateRemainingWorkHours(a, ranges)
			for i := range out {
				out[i] += vals[i]
			}
		}
		return out
	}
	remHours := t.RemainingWork.Hours(f.Properties)
	if remHours <= 0 {
		return make([]float64, n)
	}
	cal := f.TaskCalendar(t)
	start, end := taskLateRemainingWindow(t, cal, f.Properties)
	if start.IsZero() || end.IsZero() {
		return make([]float64, n)
	}
	return segmentWorkHours(cal, []TimephasedWork{{
		Start: start, Finish: end, Total: Duration{Amount: remHours, Units: Hours},
	}}, ranges, f.Properties)
}

func (f *File) leafTaskActualCost(t *Task, ranges []DateRange) []float64 {
	return f.leafTaskActualCostWithAssns(t, f.TaskAssignments(t.UniqueID), ranges)
}

func (f *File) leafTaskActualCostWithAssns(t *Task, assns []*Assignment, ranges []DateRange) []float64 {
	n := len(ranges)
	out := make([]float64, n)
	hasCostResource := false
	for _, a := range assns {
		if r := f.ResourceByID(a.ResourceUniqueID); r != nil && r.Type == CostResource {
			hasCostResource = true
		}
		vals := f.AssignmentTimephasedActualCost(a, ranges)
		for i := range out {
			out[i] += vals[i]
		}
	}
	if !hasCostResource && t.FixedCost != 0 {
		fc := f.taskActualFixedCost(t, assns, ranges)
		for i := range out {
			out[i] += fc[i]
		}
	}
	if len(assns) == 0 && t.FixedCost == 0 && t.ActualCost != 0 {
		cal := f.TaskCalendar(t)
		start, end := taskActualWindow(t, cal, f.Properties)
		if !start.IsZero() && !end.IsZero() {
			return SegmentCost(cal, []TimephasedCost{{Start: start, Finish: end, Total: t.ActualCost}}, ranges)
		}
	}
	return out
}

func (f *File) leafTaskRemainingCost(t *Task, ranges []DateRange) []float64 {
	return f.leafTaskRemainingCostWithAssns(t, f.TaskAssignments(t.UniqueID), ranges)
}

func (f *File) leafTaskRemainingCostWithAssns(t *Task, assns []*Assignment, ranges []DateRange) []float64 {
	n := len(ranges)
	out := make([]float64, n)
	hasCostResource := false
	for _, a := range assns {
		if r := f.ResourceByID(a.ResourceUniqueID); r != nil && r.Type == CostResource {
			hasCostResource = true
		}
		vals := f.AssignmentTimephasedRemainingCost(a, ranges)
		for i := range out {
			out[i] += vals[i]
		}
	}
	if !hasCostResource && t.FixedCost != 0 {
		fc := f.taskRemainingFixedCost(t, assns, ranges)
		for i := range out {
			out[i] += fc[i]
		}
	}
	if len(assns) == 0 && t.FixedCost == 0 && t.RemainingCost != 0 {
		cal := f.TaskCalendar(t)
		start, end := taskRemainingWindow(t, cal, f.Properties)
		if !start.IsZero() && !end.IsZero() {
			return SegmentCost(cal, []TimephasedCost{{Start: start, Finish: end, Total: t.RemainingCost}}, ranges)
		}
	}
	return out
}

func (f *File) leafTaskBaselineCost(t *Task, baseline int, ranges []DateRange) []float64 {
	return f.leafTaskBaselineCostWithAssns(t, f.TaskAssignments(t.UniqueID), baseline, ranges)
}

func (f *File) leafTaskBaselineCostWithAssns(t *Task, assns []*Assignment, baseline int, ranges []DateRange) []float64 {
	n := len(ranges)
	if len(assns) > 0 {
		out := make([]float64, n)
		var sum float64
		for _, a := range assns {
			vals := f.AssignmentTimephasedBaselineCost(a, baseline, ranges)
			for i, v := range vals {
				out[i] += v
				sum += v
			}
		}
		if sum != 0 {
			return out
		}
	}
	bcal := f.BaselineCalendar()
	if bcal == nil {
		bcal = f.TaskCalendar(t)
	}
	if spans := t.TimephasedBaselineCost[baseline]; len(spans) > 0 {
		return SegmentCost(bcal, spans, ranges)
	}
	b := entityBaseline(t.Baseline, t.Baselines, baseline)
	if b != nil && b.Cost != 0 && !b.Start.IsZero() && !b.Finish.IsZero() {
		return SegmentCost(bcal, []TimephasedCost{{Start: b.Start, Finish: b.Finish, Total: b.Cost}}, ranges)
	}
	return make([]float64, n)
}

func (f *File) leafTaskLateRemainingCost(t *Task, ranges []DateRange) []float64 {
	return f.leafTaskLateRemainingCostWithAssns(t, f.TaskAssignments(t.UniqueID), ranges)
}

func (f *File) leafTaskLateRemainingCostWithAssns(t *Task, assns []*Assignment, ranges []DateRange) []float64 {
	n := len(ranges)
	out := make([]float64, n)
	hasCostResource := false
	for _, a := range assns {
		if r := f.ResourceByID(a.ResourceUniqueID); r != nil && r.Type == CostResource {
			hasCostResource = true
		}
		vals := f.AssignmentTimephasedLateRemainingCost(a, ranges)
		for i := range out {
			out[i] += vals[i]
		}
	}
	if !hasCostResource && t.FixedCost != 0 {
		fc := f.taskLateRemainingFixedCost(t, assns, ranges)
		for i := range out {
			out[i] += fc[i]
		}
	}
	if len(assns) == 0 && t.FixedCost == 0 && t.RemainingCost != 0 {
		cal := f.TaskCalendar(t)
		start, end := taskLateRemainingWindow(t, cal, f.Properties)
		if !start.IsZero() && !end.IsZero() {
			return SegmentCost(cal, []TimephasedCost{{Start: start, Finish: end, Total: t.RemainingCost}}, ranges)
		}
	}
	return out
}

func (f *File) taskActualFixedCost(t *Task, assns []*Assignment, ranges []DateRange) []float64 {
	out := make([]float64, len(ranges))
	if t.FixedCost == 0 {
		return out
	}
	switch t.FixedCostAccrual {
	case "Start":
		if t.PercentComplete > 0 || !t.ActualStart.IsZero() {
			start := t.ActualStart
			if start.IsZero() {
				start = t.Start
			}
			if idx := bucketForInstant(ranges, start); idx >= 0 {
				out[idx] = t.FixedCost
			}
		}
		return out
	case "End":
		if t.PercentComplete >= 100 || !t.ActualFinish.IsZero() {
			end := t.ActualFinish
			if end.IsZero() {
				end = t.Finish
			}
			if idx := bucketForEnd(ranges, end); idx >= 0 {
				out[idx] = t.FixedCost
			}
		}
		return out
	default: // Prorated
		actCost := t.FixedCost * clamp01(t.PercentComplete/100.0)
		if actCost == 0 {
			return out
		}
		actW := f.leafTaskActualWorkHoursWithAssns(t, assns, ranges)
		cal := f.TaskCalendar(t)
		start, end := taskActualWindow(t, cal, f.Properties)
		return prorateCostByWeights(actCost, actW, cal, start, end, ranges)
	}
}

func (f *File) taskRemainingFixedCost(t *Task, assns []*Assignment, ranges []DateRange) []float64 {
	out := make([]float64, len(ranges))
	if t.FixedCost == 0 {
		return out
	}
	switch t.FixedCostAccrual {
	case "Start":
		if t.PercentComplete == 0 && t.ActualStart.IsZero() {
			if idx := bucketForInstant(ranges, t.Start); idx >= 0 {
				out[idx] = t.FixedCost
			}
		}
		return out
	case "End":
		if t.PercentComplete < 100 && t.ActualFinish.IsZero() {
			if idx := bucketForEnd(ranges, t.Finish); idx >= 0 {
				out[idx] = t.FixedCost
			}
		}
		return out
	default: // Prorated
		remCost := t.FixedCost * (1.0 - clamp01(t.PercentComplete/100.0))
		if remCost == 0 {
			return out
		}
		remW := f.leafTaskRemainingWorkHoursWithAssns(t, assns, ranges)
		cal := f.TaskCalendar(t)
		start, end := taskRemainingWindow(t, cal, f.Properties)
		return prorateCostByWeights(remCost, remW, cal, start, end, ranges)
	}
}

func (f *File) taskLateRemainingFixedCost(t *Task, assns []*Assignment, ranges []DateRange) []float64 {
	out := make([]float64, len(ranges))
	if t.FixedCost == 0 {
		return out
	}
	cal := f.TaskCalendar(t)
	lateStart, lateEnd := taskLateRemainingWindow(t, cal, f.Properties)
	switch t.FixedCostAccrual {
	case "Start":
		if t.PercentComplete == 0 && t.ActualStart.IsZero() {
			if idx := bucketForInstant(ranges, lateStart); idx >= 0 {
				out[idx] = t.FixedCost
			}
		}
		return out
	case "End":
		if t.PercentComplete < 100 && t.ActualFinish.IsZero() {
			if idx := bucketForEnd(ranges, lateEnd); idx >= 0 {
				out[idx] = t.FixedCost
			}
		}
		return out
	default:
		remCost := t.FixedCost * (1.0 - clamp01(t.PercentComplete/100.0))
		if remCost == 0 {
			return out
		}
		lateRemW := f.leafTaskLateRemainingWorkHoursWithAssns(t, assns, ranges)
		return prorateCostByWeights(remCost, lateRemW, cal, lateStart, lateEnd, ranges)
	}
}

// --- Task duration weighting helpers ---

func (f *File) leafTaskActualDurationHours(t *Task, ranges []DateRange) []float64 {
	durHours := t.ActualDuration.Hours(f.Properties)
	if durHours <= 0 && t.PercentComplete > 0 && t.Duration.Amount > 0 {
		durHours = t.Duration.Hours(f.Properties) * clamp01(t.PercentComplete/100.0)
	}
	if durHours <= 0 {
		return make([]float64, len(ranges))
	}
	cal := f.TaskCalendar(t)
	start, end := taskActualWindow(t, cal, f.Properties)
	if start.IsZero() || end.IsZero() {
		return make([]float64, len(ranges))
	}
	return segmentWorkHours(cal, []TimephasedWork{{
		Start: start, Finish: end, Total: Duration{Amount: durHours, Units: Hours},
	}}, ranges, f.Properties)
}

func (f *File) leafTaskRemainingDurationHours(t *Task, ranges []DateRange) []float64 {
	durHours := t.RemainingDuration.Hours(f.Properties)
	if durHours <= 0 && t.PercentComplete < 100 && t.Duration.Amount > 0 && t.ActualFinish.IsZero() {
		durHours = t.Duration.Hours(f.Properties) * (1.0 - clamp01(t.PercentComplete/100.0))
	}
	if durHours <= 0 {
		return make([]float64, len(ranges))
	}
	cal := f.TaskCalendar(t)
	start, end := taskRemainingWindow(t, cal, f.Properties)
	if start.IsZero() || end.IsZero() {
		return make([]float64, len(ranges))
	}
	return segmentWorkHours(cal, []TimephasedWork{{
		Start: start, Finish: end, Total: Duration{Amount: durHours, Units: Hours},
	}}, ranges, f.Properties)
}

func (f *File) leafTaskBaselineDurationHours(t *Task, baseline int, ranges []DateRange) []float64 {
	b := entityBaseline(t.Baseline, t.Baselines, baseline)
	if b == nil || b.Start.IsZero() || b.Finish.IsZero() {
		return make([]float64, len(ranges))
	}
	durHours := b.Duration.Hours(f.Properties)
	if durHours <= 0 {
		return make([]float64, len(ranges))
	}
	bcal := f.BaselineCalendar()
	if bcal == nil {
		bcal = f.TaskCalendar(t)
	}
	return segmentWorkHours(bcal, []TimephasedWork{{
		Start: b.Start, Finish: b.Finish, Total: Duration{Amount: durHours, Units: Hours},
	}}, ranges, f.Properties)
}

func (f *File) leafTaskLateRemainingDurationHours(t *Task, ranges []DateRange) []float64 {
	durHours := t.RemainingDuration.Hours(f.Properties)
	if durHours <= 0 && t.PercentComplete < 100 && t.Duration.Amount > 0 && t.ActualFinish.IsZero() {
		durHours = t.Duration.Hours(f.Properties) * (1.0 - clamp01(t.PercentComplete/100.0))
	}
	if durHours <= 0 {
		return make([]float64, len(ranges))
	}
	cal := f.TaskCalendar(t)
	start, end := taskLateRemainingWindow(t, cal, f.Properties)
	if start.IsZero() || end.IsZero() {
		return make([]float64, len(ranges))
	}
	return segmentWorkHours(cal, []TimephasedWork{{
		Start: start, Finish: end, Total: Duration{Amount: durHours, Units: Hours},
	}}, ranges, f.Properties)
}

func taskActualWindow(t *Task, cal *Calendar, props *Properties) (time.Time, time.Time) {
	start := t.ActualStart
	if start.IsZero() {
		start = t.Start
	}
	end := t.ActualFinish
	if end.IsZero() {
		end = t.Stop
	}
	if end.IsZero() && cal != nil && !start.IsZero() {
		if m := t.ActualDuration.Minutes(props); m > 0 {
			end = cal.AdvanceByWork(start, m)
		}
	}
	if end.IsZero() {
		end = t.Finish
	}
	return start, end
}

func taskRemainingWindow(t *Task, cal *Calendar, props *Properties) (time.Time, time.Time) {
	if t.ActualStart.IsZero() && t.PercentComplete == 0 {
		return t.Start, t.Finish
	}
	start := t.Resume
	if start.IsZero() || (!t.Finish.IsZero() && t.Finish.Before(start)) {
		if !t.Stop.IsZero() && cal != nil {
			start = cal.NextWorkStart(t.Stop)
		} else if !t.ActualStart.IsZero() && cal != nil && t.ActualDuration.Amount > 0 {
			start = cal.NextWorkStart(cal.AdvanceByWork(t.ActualStart, t.ActualDuration.Minutes(props)))
		} else {
			start = t.Start
		}
	}
	return start, t.Finish
}

func taskLateRemainingWindow(t *Task, cal *Calendar, props *Properties) (time.Time, time.Time) {
	if t.LateFinish.IsZero() {
		return taskRemainingWindow(t, cal, props)
	}
	lateEnd := t.LateFinish
	if t.ActualStart.IsZero() && t.PercentComplete == 0 {
		lateStart := t.LateStart
		if lateStart.IsZero() || lateEnd.Before(lateStart) {
			lateStart = t.Start
		}
		return lateStart, lateEnd
	}
	remStart, remEnd := taskRemainingWindow(t, cal, props)
	if !remEnd.IsZero() && lateEnd.Equal(remEnd) {
		return remStart, lateEnd
	}
	var remMin float64
	if cal != nil && !remStart.IsZero() && !remEnd.IsZero() && remEnd.After(remStart) {
		remMin = cal.WorkMinutesBetween(remStart, remEnd)
	}
	if remMin <= 0 {
		remMin = t.RemainingDuration.Minutes(props)
	}
	var lateStart time.Time
	if cal != nil && remMin > 0 {
		lateStart = cal.RetreatByWork(lateEnd, remMin)
	} else {
		lateStart = t.LateStart
	}
	if lateStart.IsZero() || lateEnd.Before(lateStart) {
		lateStart = remStart
	}
	return lateStart, lateEnd
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func absFloat(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}
