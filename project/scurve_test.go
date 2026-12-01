package project

import (
	"math"
	"testing"
	"time"
)

func standardCal() *Calendar {
	c := NewCalendar()
	c.UniqueID = 1
	c.Name = "Standard"
	for _, d := range []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday} {
		c.SetWorkingDay(d, true)
		c.Hours[d] = []TimeRange{
			{Start: 8 * time.Hour, End: 12 * time.Hour},
			{Start: 13 * time.Hour, End: 17 * time.Hour},
		}
	}
	c.SetWorkingDay(time.Saturday, false)
	c.SetWorkingDay(time.Sunday, false)
	return c
}

func near(a, b, tol float64) bool {
	return math.Abs(a-b) <= tol
}

func TestDurationConvert(t *testing.T) {
	props := &Properties{MinutesPerDay: 600, MinutesPerWeek: 3000, DaysPerMonth: 22} // 10h/day

	d := Duration{Amount: 2, Units: Days}
	if got := d.Hours(props); !near(got, 20, 1e-9) {
		t.Errorf("2d with 10h/day = %v h, want 20", got)
	}
	if got := d.Hours(nil); !near(got, 16, 1e-9) {
		t.Errorf("2d with defaults = %v h, want 16", got)
	}
	if got := (Duration{Amount: 90, Units: Minutes}).Convert(Hours, nil); !near(got.Amount, 1.5, 1e-9) || got.Units != Hours {
		t.Errorf("90m -> Hours = %+v, want 1.5h", got)
	}
	if got := (Duration{Amount: 1, Units: ElapsedDays}).Hours(props); !near(got, 24, 1e-9) {
		t.Errorf("1ed = %v h, want 24", got)
	}
	if got := (Duration{Amount: 1, Units: Weeks}).Convert(Days, props); !near(got.Amount, 5, 1e-9) {
		t.Errorf("1w -> Days = %+v, want 5d", got)
	}
	if got := (Duration{Amount: 1, Units: Months}).Convert(Days, props); !near(got.Amount, 22, 1e-9) {
		t.Errorf("1mo -> Days = %+v, want 22d", got)
	}
}

func TestIntersectCalendarsAndRetreatByWork(t *testing.T) {
	taskCal := standardCal() // Mon-Fri 08:00-12:00, 13:00-17:00
	resCal := NewCalendar()
	resCal.UniqueID = 2
	for _, d := range []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday} {
		resCal.SetWorkingDay(d, true)
		resCal.Hours[d] = []TimeRange{{Start: 10 * time.Hour, End: 16 * time.Hour}}
	}
	resCal.SetWorkingDay(time.Friday, false)
	resCal.SetWorkingDay(time.Saturday, false)
	resCal.SetWorkingDay(time.Sunday, false)

	combined := IntersectCalendars(taskCal, resCal)
	mon := time.Date(2026, 5, 4, 0, 0, 0, 0, time.UTC)
	fri := time.Date(2026, 5, 8, 0, 0, 0, 0, time.UTC)

	// Intersection on Monday: [10:00..12:00] and [13:00..16:00] = 5h.
	if got := combined.WorkMinutesBetween(mon, mon.AddDate(0, 0, 1)); !near(got, 300, 1e-9) {
		t.Errorf("Monday combined work = %v min, want 300", got)
	}
	if combined.WorkingOn(fri) {
		t.Error("Friday should be non-working in intersection")
	}

	// Child calendar with exception on top of an intersected calendar (used by
	// additional working hours helper).
	child := NewCalendar()
	child.Parent = combined
	child.Exceptions = []*CalendarException{{
		FromDate: fri, ToDate: fri,
		Ranges: []TimeRange{{Start: 9 * time.Hour, End: 12 * time.Hour}},
	}}
	if !child.WorkingOn(fri) || !near(child.WorkMinutesBetween(fri, fri.AddDate(0, 0, 1)), 180, 1e-9) {
		t.Error("child exception on top of combined calendar failed")
	}
	if !near(child.WorkMinutesBetween(mon, mon.AddDate(0, 0, 1)), 300, 1e-9) {
		t.Error("child non-exception day did not delegate to combined parent")
	}

	// RetreatByWork is the inverse of AdvanceByWork across weekends.
	start := time.Date(2026, 5, 7, 13, 0, 0, 0, time.UTC) // Thu 13:00
	end := taskCal.AdvanceByWork(start, 20*60)             // +4h Thu +8h Fri +8h Mon = Mon 17:00
	wantEnd := time.Date(2026, 5, 11, 17, 0, 0, 0, time.UTC)
	if !end.Equal(wantEnd) {
		t.Fatalf("AdvanceByWork = %v, want %v", end, wantEnd)
	}
	back := taskCal.RetreatByWork(end, 20*60)
	if !back.Equal(start) {
		t.Errorf("RetreatByWork = %v, want %v", back, start)
	}
}

func TestAssignmentCalendarIgnoreResourceAndBaseline(t *testing.T) {
	f := New()
	std := standardCal()
	resCal := NewCalendar()
	resCal.UniqueID = 2
	resCal.Name = "PartTime"
	for d := time.Monday; d <= time.Friday; d++ {
		resCal.SetWorkingDay(d, true)
		resCal.Hours[d] = []TimeRange{{Start: 10 * time.Hour, End: 14 * time.Hour}}
	}
	blCal := NewCalendar()
	blCal.UniqueID = 3
	blCal.Name = "BaselineCal"
	f.AddCalendar(std)
	f.AddCalendar(resCal)
	f.AddCalendar(blCal)
	f.DefaultCalendar = std
	f.Properties.BaselineCalendarName = "BaselineCal"

	if f.BaselineCalendar() != blCal {
		t.Errorf("BaselineCalendar = %v, want BaselineCal", f.BaselineCalendar())
	}

	t1 := &Task{UniqueID: 1, CalendarUniqueID: 1, IgnoreResourceCalendar: true}
	t2 := &Task{UniqueID: 2, CalendarUniqueID: 1, IgnoreResourceCalendar: false}
	f.AddTask(t1)
	f.AddTask(t2)
	f.AddResource(&Resource{UniqueID: 10, Type: WorkResource, CalendarUniqueID: 2})

	a1 := &Assignment{UniqueID: 100, TaskUniqueID: 1, ResourceUniqueID: 10}
	a2 := &Assignment{UniqueID: 101, TaskUniqueID: 2, ResourceUniqueID: 10}
	mon := time.Date(2026, 5, 4, 0, 0, 0, 0, time.UTC)
	if got := f.AssignmentCalendar(a1).WorkMinutesBetween(mon, mon.AddDate(0, 0, 1)); !near(got, 480, 1e-9) {
		t.Errorf("IgnoreResourceCalendar=true got %v min, want 480", got)
	}
	// Intersection of [8..12, 13..17] and [10..14] = [10..12, 13..14] = 3h = 180m.
	if got := f.AssignmentCalendar(a2).WorkMinutesBetween(mon, mon.AddDate(0, 0, 1)); !near(got, 180, 1e-9) {
		t.Errorf("intersected calendar got %v min, want 180", got)
	}
}

func TestCreateTimescale(t *testing.T) {
	// Months across a year boundary.
	start := time.Date(2026, 11, 15, 10, 0, 0, 0, time.UTC)
	end := time.Date(2027, 2, 10, 17, 0, 0, 0, time.UTC)
	months := CalendarMonths(start, end)
	if len(months) != 4 {
		t.Fatalf("CalendarMonths count = %d, want 4", len(months))
	}
	if !months[0].Start.Equal(time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)) ||
		!months[3].End.Equal(time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("months bounds = %v..%v", months[0].Start, months[3].End)
	}

	// Weeks with Sunday start vs Monday start for Wednesday 2026-05-06.
	wed := time.Date(2026, 5, 6, 14, 0, 0, 0, time.UTC)
	wMon := CreateTimescaleCount(wed, 2, TimescaleWeeks, time.Monday)
	if wMon[0].Start.Weekday() != time.Monday || !wMon[0].Start.Equal(time.Date(2026, 5, 4, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("Monday week start = %v (%s)", wMon[0].Start, wMon[0].Start.Weekday())
	}
	wSun := CreateTimescaleCount(wed, 2, TimescaleWeeks, time.Sunday)
	if wSun[0].Start.Weekday() != time.Sunday || !wSun[0].Start.Equal(time.Date(2026, 5, 3, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("Sunday week start = %v (%s)", wSun[0].Start, wSun[0].Start.Weekday())
	}

	// Quarters & Thirds of months.
	q := CreateTimescale(time.Date(2026, 2, 10, 0, 0, 0, 0, time.UTC), time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC), TimescaleQuarters, time.Monday)
	if len(q) != 3 || q[0].Start.Month() != time.January || q[2].Start.Month() != time.July {
		t.Errorf("quarters = %+v", q)
	}
	thirds := CreateTimescaleCount(time.Date(2026, 2, 5, 0, 0, 0, 0, time.UTC), 3, TimescaleThirdsOfMonths, time.Monday)
	if !thirds[2].End.Equal(time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("thirds of Feb end = %v, want Mar 1", thirds[2].End)
	}
}

func TestSegmentWorkAndCost(t *testing.T) {
	cal := standardCal()
	// Add a holiday on May 1, 2026 (Friday) so May starts working on Mon May 4.
	cal.Exceptions = []*CalendarException{{
		Name: "May Day", FromDate: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC),
		ToDate: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC),
	}}

	// Span from Thu Apr 30 08:00 to Tue May 5 17:00:
	// Working days: Apr 30 (8h), May 1 (holiday 0h), May 2-3 (wknd 0h), May 4 (8h), May 5 (8h) = 24h total.
	// Use MPP-style Minutes units for Total to verify cross-unit handling.
	spans := []TimephasedWork{
		{
			Start:   time.Date(2026, 4, 30, 8, 0, 0, 0, time.UTC),
			Finish:  time.Date(2026, 5, 5, 17, 0, 0, 0, time.UTC),
			Total:   Duration{Amount: 24 * 60, Units: Minutes},
			PerHour: Duration{Amount: 60, Units: Minutes},
		},
		// Non-working Saturday span (4h on Sat May 2) -> falls in May via wall-clock!
		{
			Start:   time.Date(2026, 5, 2, 9, 0, 0, 0, time.UTC),
			Finish:  time.Date(2026, 5, 2, 13, 0, 0, 0, time.UTC),
			Total:   Duration{Amount: 4, Units: Hours},
			PerHour: Duration{Amount: 1, Units: Hours},
		},
	}

	months := CalendarMonths(time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 5, 31, 0, 0, 0, 0, time.UTC))
	got := SegmentWork(cal, spans, months, Hours, nil)
	if !near(got[0].Amount, 8, 1e-6) || !near(got[1].Amount, 20, 1e-6) {
		t.Errorf("SegmentWork Apr/May = [%.2fh, %.2fh], want [8h, 20h]", got[0].Amount, got[1].Amount)
	}

	// Cost segmentation across the exact same boundary.
	costs := []TimephasedCost{{
		Start:  time.Date(2026, 4, 30, 8, 0, 0, 0, time.UTC),
		Finish: time.Date(2026, 5, 5, 17, 0, 0, 0, time.UTC),
		Total:  2400,
	}}
	gotC := SegmentCost(cal, costs, months)
	if !near(gotC[0], 800, 1e-6) || !near(gotC[1], 1600, 1e-6) {
		t.Errorf("SegmentCost Apr/May = [%.2f, %.2f], want [800, 1600]", gotC[0], gotC[1])
	}
}

func TestAssignmentMonthlyWorkAndFallbacks(t *testing.T) {
	f := New()
	cal := standardCal()
	f.AddCalendar(cal)
	f.DefaultCalendar = cal

	// Task spans Apr 27..May 8 (10 working days = 80h).
	// Partially done: 4d actual (Apr 27..Apr 30 = 32h), 6d remaining (May 1..May 8 = 48h).
	// Late finish pushed to Jun 5 (so remaining 6d lands in May 29..Jun 5: May 29=8h, Jun 1-5=40h).
	// Baseline0 has Start Apr 27..May 8, Work 80h, with NO TimephasedBaselineWork (tests flat fallback!).
	// Also NO TimephasedWork or TimephasedActualWork (tests flat fallbacks!).
	apr27 := time.Date(2026, 4, 27, 8, 0, 0, 0, time.UTC)
	apr30 := time.Date(2026, 4, 30, 17, 0, 0, 0, time.UTC)
	may01 := time.Date(2026, 5, 1, 8, 0, 0, 0, time.UTC)
	may08 := time.Date(2026, 5, 8, 17, 0, 0, 0, time.UTC)
	jun05 := time.Date(2026, 6, 5, 17, 0, 0, 0, time.UTC)

	f.AddTask(&Task{
		UniqueID: 1, ID: 1, Name: "Design",
		Start: apr27, Finish: may08,
		ActualStart: apr27, Stop: apr30, Resume: may01,
		LateStart: apr27, LateFinish: jun05,
		Duration:          Duration{Amount: 10, Units: Days},
		ActualDuration:    Duration{Amount: 4, Units: Days},
		RemainingDuration: Duration{Amount: 6, Units: Days},
		PercentComplete:   40,
		Work:              Duration{Amount: 80, Units: Hours},
		ActualWork:        Duration{Amount: 32, Units: Hours},
		RemainingWork:     Duration{Amount: 48, Units: Hours},
	})
	a := &Assignment{
		UniqueID: 10, TaskUniqueID: 1, ResourceUniqueID: 2, Units: 100,
		Start: apr27, Finish: may08,
		ActualStart: apr27, Stop: apr30, Resume: may01,
		Work:          Duration{Amount: 80, Units: Hours},
		ActualWork:    Duration{Amount: 32, Units: Hours},
		RemainingWork: Duration{Amount: 48, Units: Hours},
		Baseline:      &Baseline{Start: apr27, Finish: may08, Work: Duration{Amount: 80, Units: Hours}},
	}
	f.AddResource(&Resource{UniqueID: 2, Name: "Eng", Type: WorkResource})
	f.AddAssignment(a)

	monthly := f.AssignmentMonthlyWork(a, 0)
	if len(monthly) != 3 { // Apr, May, Jun
		t.Fatalf("got %d months, want 3 (Apr, May, Jun): %+v", len(monthly), monthly)
	}

	// April: Actual=32, Remaining=0, Planned=32, Baseline=32, Late=32
	if !near(monthly[0].Actual, 32, 1e-6) || !near(monthly[0].Remaining, 0, 1e-6) || !near(monthly[0].Planned, 32, 1e-6) || !near(monthly[0].Baseline, 32, 1e-6) || !near(monthly[0].Late, 32, 1e-6) {
		t.Errorf("Apr = %+v", monthly[0])
	}
	// May: Actual=0, Remaining=48, Planned=48, Baseline=48, Late=8 (Fri May 29)
	if !near(monthly[1].Actual, 0, 1e-6) || !near(monthly[1].Remaining, 48, 1e-6) || !near(monthly[1].Planned, 48, 1e-6) || !near(monthly[1].Baseline, 48, 1e-6) || !near(monthly[1].Late, 8, 1e-6) {
		t.Errorf("May = %+v", monthly[1])
	}
	// June: Actual=0, Remaining=0, Planned=0, Baseline=0, Late=40 (Jun 1..5)
	if !near(monthly[2].Late, 40, 1e-6) || !near(monthly[2].CumulativeLate, 80, 1e-6) || !near(monthly[2].CumulativePlanned, 80, 1e-6) {
		t.Errorf("Jun = %+v", monthly[2])
	}
}

func TestTimephasedCostRateTableTransitionAndAccrual(t *testing.T) {
	f := New()
	cal := standardCal()
	f.AddCalendar(cal)
	f.DefaultCalendar = cal

	// Rate increases on May 6 from $800/day ($100/h) to $1600/day ($200/h), plus $50 cost per use.
	res := &Resource{
		UniqueID: 2, Name: "Senior", Type: WorkResource, AccrueAt: "Prorated",
		CostRateTables: [5][]CostRateTableEntry{{
			{End: time.Date(2026, 5, 5, 23, 59, 0, 0, time.UTC), StandardRate: 800, StandardRateUnits: Days, OvertimeRate: 150, OvertimeRateUnits: Hours, CostPerUse: 50},
			{Start: time.Date(2026, 5, 6, 0, 0, 0, 0, time.UTC), StandardRate: 1600, StandardRateUnits: Days, OvertimeRate: 300, OvertimeRateUnits: Hours},
		}},
	}
	f.AddResource(res)

	// Assignment runs Mon May 4..Thu May 7 (4 working days = 32h):
	// May 4-5 (16h @ $100/h = $1600) + May 6-7 (16h @ $200/h = $3200) + $50 CostPerUse = $4850!
	may4 := time.Date(2026, 5, 4, 8, 0, 0, 0, time.UTC)
	may7 := time.Date(2026, 5, 7, 17, 0, 0, 0, time.UTC)
	f.AddTask(&Task{UniqueID: 1, Start: may4, Finish: may7, Duration: Duration{Amount: 4, Units: Days}, FixedCost: 500, FixedCostAccrual: "End"})
	a := &Assignment{
		UniqueID: 10, TaskUniqueID: 1, ResourceUniqueID: 2, Units: 100,
		Start: may4, Finish: may7,
		Work:          Duration{Amount: 32, Units: Hours},
		RemainingWork: Duration{Amount: 32, Units: Hours},
	}
	f.AddAssignment(a)

	// Single May bucket crosses the May 6 transition mid-month!
	months := CalendarMonths(may4, may7)
	assnCost := f.AssignmentTimephasedRemainingCost(a, months)
	if !near(assnCost[0], 4850, 1e-6) {
		t.Errorf("Assignment cost across mid-month rate change = %.2f, want 4850", assnCost[0])
	}
	// Task cost adds FixedCost ($500 accrued at End).
	taskCost := f.TaskTimephasedRemainingCost(f.TaskByID(1), months)
	if !near(taskCost[0], 5350, 1e-6) {
		t.Errorf("Task cost (with FixedCost) = %.2f, want 5350", taskCost[0])
	}

	// Verify AccrueAt="Start" vs "End" across a month boundary.
	resEnd := &Resource{UniqueID: 3, Name: "Vendor", Type: CostResource, AccrueAt: "End"}
	f.AddResource(resEnd)
	apr27 := time.Date(2026, 4, 27, 8, 0, 0, 0, time.UTC)
	f.AddTask(&Task{UniqueID: 2, Start: apr27, Finish: may7, Duration: Duration{Amount: 8, Units: Days}})
	aCost := &Assignment{
		UniqueID: 11, TaskUniqueID: 2, ResourceUniqueID: 3,
		Start: apr27, Finish: may7, Cost: 1000, RemainingCost: 1000,
	}
	f.AddAssignment(aCost)
	twoMonths := CalendarMonths(apr27, may7)
	c := f.AssignmentTimephasedRemainingCost(aCost, twoMonths)
	if !near(c[0], 0, 1e-6) || !near(c[1], 1000, 1e-6) {
		t.Errorf("CostResource AccrueAt=End Apr/May = [%.2f, %.2f], want [0, 1000]", c[0], c[1])
	}
}

func TestSCurveAllWeightsAndSummaryRollup(t *testing.T) {
	f := New()
	cal := standardCal()
	f.AddCalendar(cal)
	f.DefaultCalendar = cal

	apr27 := time.Date(2026, 4, 27, 8, 0, 0, 0, time.UTC) // Mon
	apr30 := time.Date(2026, 4, 30, 17, 0, 0, 0, time.UTC) // Thu (4d in Apr)
	may01 := time.Date(2026, 5, 1, 8, 0, 0, 0, time.UTC)  // Fri
	may08 := time.Date(2026, 5, 8, 17, 0, 0, 0, time.UTC) // Fri (6d in May)

	// Summary task 1 -> active leaf 2 + inactive leaf 3 (must be excluded!).
	sumTask := &Task{UniqueID: 1, ID: 1, Name: "Phase 1", Summary: true, Start: apr27, Finish: may08}
	leaf := &Task{
		UniqueID: 2, ID: 2, ParentUniqueID: 1, Name: "Build",
		Start: apr27, Finish: may08, LateStart: apr27, LateFinish: may08,
		ActualStart: apr27, Stop: apr30, Resume: may01,
		Duration: Duration{Amount: 10, Units: Days}, ActualDuration: Duration{Amount: 4, Units: Days}, RemainingDuration: Duration{Amount: 6, Units: Days},
		PercentComplete: 40,
		Work:            Duration{Amount: 80, Units: Hours}, ActualWork: Duration{Amount: 32, Units: Hours}, RemainingWork: Duration{Amount: 48, Units: Hours},
		Baseline: &Baseline{Start: apr27, Finish: may08, Duration: Duration{Amount: 10, Units: Days}, Work: Duration{Amount: 80, Units: Hours}, Cost: 8000},
		// Task-level timephased baseline work (assignment has none) -> verifies task fallback!
		TimephasedBaselineWork: map[int][]TimephasedWork{
			1: {{Start: apr27, Finish: apr30, Total: Duration{Amount: 40, Units: Hours}}, {Start: may01, Finish: may08, Total: Duration{Amount: 40, Units: Hours}}},
		},
		TimephasedBaselineCost: map[int][]TimephasedCost{
			1: {{Start: apr27, Finish: apr30, Total: 4000}, {Start: may01, Finish: may08, Total: 4000}},
		},
	}
	inactive := &Task{
		UniqueID: 3, ID: 3, ParentUniqueID: 1, Name: "Dropped", Inactive: true,
		Start: apr27, Finish: may08, Duration: Duration{Amount: 10, Units: Days}, Work: Duration{Amount: 999, Units: Hours},
	}
	f.AddTask(sumTask)
	f.AddTask(leaf)
	f.AddTask(inactive)

	res := &Resource{UniqueID: 10, Name: "Dev", Type: WorkResource, StandardRate: 100, StandardRateUnits: Hours}
	f.AddResource(res)
	f.AddAssignment(&Assignment{
		UniqueID: 100, TaskUniqueID: 2, ResourceUniqueID: 10, Units: 100,
		Start: apr27, Finish: may08, ActualStart: apr27, Stop: apr30, Resume: may01,
		Work: Duration{Amount: 80, Units: Hours}, ActualWork: Duration{Amount: 32, Units: Hours}, RemainingWork: Duration{Amount: 48, Units: Hours},
		Cost: 8000, ActualCost: 3200, RemainingCost: 4800,
	})

	// Test all 3 weights with Baseline1 (stored on Task.TimephasedBaselineWork[1]!).
	scW := f.SCurve(SCurveOptions{Weight: WeightWork, Baseline: 1})
	scC := f.SCurve(SCurveOptions{Weight: WeightCost, Baseline: 1})
	scD := f.SCurve(SCurveOptions{Weight: WeightDuration, Baseline: 0})

	if len(scW) != 2 || len(scC) != 2 || len(scD) != 2 {
		t.Fatalf("lengths W=%d C=%d D=%d, want 2", len(scW), len(scC), len(scD))
	}
	// Work: Apr(Actual=32, Rem=0, BL1=40), May(Actual=0, Rem=48, BL1=40). Inactive 999h excluded.
	if !near(scW[0].Actual, 32, 1e-6) || !near(scW[0].Baseline, 40, 1e-6) || !near(scW[1].Remaining, 48, 1e-6) || !near(scW[1].CumulativePlanned, 80, 1e-6) {
		t.Errorf("SCurve WeightWork = %+v", scW)
	}
	// Cost: Apr(Actual=3200, BL1=4000), May(Rem=4800, BL1=4000).
	if !near(scC[0].Actual, 3200, 1e-6) || !near(scC[0].Baseline, 4000, 1e-6) || !near(scC[1].Remaining, 4800, 1e-6) || !near(scC[1].CumulativePlanned, 8000, 1e-6) {
		t.Errorf("SCurve WeightCost = %+v", scC)
	}
	// Duration: Apr(Actual=32h, BL0=32h), May(Rem=48h, BL0=48h).
	if !near(scD[0].Actual, 32, 1e-6) || !near(scD[0].Baseline, 32, 1e-6) || !near(scD[1].Remaining, 48, 1e-6) || !near(scD[1].CumulativeBaseline, 80, 1e-6) {
		t.Errorf("SCurve WeightDuration = %+v", scD)
	}

	// Summary task rollup matches leaf (and excludes inactive sibling).
	months := CalendarMonths(apr27, may08)
	sumWork := f.TaskTimephasedWork(sumTask, months, Hours)
	if !near(sumWork[0].Amount, 32, 1e-6) || !near(sumWork[1].Amount, 48, 1e-6) {
		t.Errorf("summary TaskTimephasedWork = %+v, want [32h, 48h]", sumWork)
	}
	sumCost := f.TaskTimephasedCost(sumTask, months)
	if !near(sumCost[0], 3200, 1e-6) || !near(sumCost[1], 4800, 1e-6) {
		t.Errorf("summary TaskTimephasedCost = %+v, want [3200, 4800]", sumCost)
	}
	sumDur := f.TaskTimephasedDuration(sumTask, months, Days)
	if !near(sumDur[0].Amount, 4, 1e-6) || !near(sumDur[1].Amount, 6, 1e-6) {
		t.Errorf("summary TaskTimephasedDuration = %+v, want [4d, 6d]", sumDur)
	}
}
