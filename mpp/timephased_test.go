// Authored By: TinToSer (github.com/tintoser)
// Developed by: Claude Sonnet

package mpp

import (
	"encoding/binary"
	"math"
	"testing"
	"time"

	"github.com/tintoser/mppgo/project"
)

// fullTimeCalendar is a 24/7 working calendar: every elapsed minute is a
// working minute, so expected values in these tests can be computed by
// plain wall-clock arithmetic rather than also modelling a calendar.
func fullTimeCalendar() *project.Calendar {
	c := project.NewCalendar()
	for d := time.Sunday; d <= time.Saturday; d++ {
		c.SetWorkingDay(d, true)
		c.Hours[d] = []project.TimeRange{{Start: 0, End: 24 * time.Hour}}
	}
	return c
}

func TestReadTimephasedPlannedWorkSummaryBlockOnly(t *testing.T) {
	cal := fullTimeCalendar()
	start := time.Date(2026, 5, 4, 8, 0, 0, 0, time.UTC)
	finish := start.AddDate(0, 0, 5)

	data := make([]byte, 26)
	// blockCount = 0 at offset 0: everything comes from the summary block.
	putDouble(data, 16, 480*1000) // 480 minutes of work, in 1000ths/minute

	items := readTimephasedPlannedWork(cal, start, finish, data)
	if len(items) != 1 {
		t.Fatalf("got %d items, want 1", len(items))
	}
	if !items[0].Start.Equal(start) || !items[0].Finish.Equal(finish) {
		t.Errorf("Start/Finish = %v/%v, want %v/%v", items[0].Start, items[0].Finish, start, finish)
	}
	if items[0].Total.Amount != 480 {
		t.Errorf("Total = %v, want 480 minutes", items[0].Total.Amount)
	}
}

func TestReadTimephasedPlannedWorkNilOrTooShort(t *testing.T) {
	cal := fullTimeCalendar()
	if got := readTimephasedPlannedWork(cal, time.Time{}, time.Time{}, nil); got != nil {
		t.Errorf("got %v, want nil", got)
	}
	if got := readTimephasedPlannedWork(cal, time.Time{}, time.Time{}, []byte{1, 2, 3}); got != nil {
		t.Errorf("got %v, want nil for too-short data", got)
	}
	if got := readTimephasedPlannedWork(nil, time.Time{}, time.Time{}, make([]byte, 26)); got != nil {
		t.Errorf("got %v, want nil for a nil calendar", got)
	}
}

func TestReadTimephasedPlannedWorkTwoBlocks(t *testing.T) {
	cal := fullTimeCalendar()
	start := time.Date(2026, 5, 4, 8, 0, 0, 0, time.UTC)

	// Header (16 bytes) + one skipped summary block (28 bytes) + two real
	// 28-byte blocks, each describing 8 hours of work over 8 elapsed hours
	// (480 minutes of each, cumulative).
	data := make([]byte, 16+28+28*2)
	putShort(data, 0, 2) // blockCount

	block1 := 16 + 28
	putDouble(data, block1+0, 480*1000) // cumulative work: 480 min
	putInt(data, block1+24, 480*80)     // cumulative elapsed: 480 min, in 80ths/minute

	block2 := block1 + 28
	putDouble(data, block2+0, 960*1000) // cumulative work: 960 min
	putInt(data, block2+24, 960*80)     // cumulative elapsed: 960 min

	items := readTimephasedPlannedWork(cal, start, time.Time{}, data)
	if len(items) != 2 {
		t.Fatalf("got %d items, want 2", len(items))
	}

	want0Finish := start.Add(8 * time.Hour)
	if !items[0].Start.Equal(start) {
		t.Errorf("item 0 Start = %v, want %v", items[0].Start, start)
	}
	if !items[0].Finish.Equal(want0Finish) {
		t.Errorf("item 0 Finish = %v, want %v", items[0].Finish, want0Finish)
	}
	if items[0].Total.Amount != 480 {
		t.Errorf("item 0 Total = %v, want 480", items[0].Total.Amount)
	}
	if items[0].PerHour.Amount != 60 {
		t.Errorf("item 0 PerHour = %v, want 60 (8h of work over 8 elapsed hours: full rate)", items[0].PerHour.Amount)
	}

	want1Finish := want0Finish.Add(8 * time.Hour)
	if !items[1].Start.Equal(want0Finish) {
		t.Errorf("item 1 Start = %v, want %v (immediately after item 0, 24/7 calendar)", items[1].Start, want0Finish)
	}
	if !items[1].Finish.Equal(want1Finish) {
		t.Errorf("item 1 Finish = %v, want %v", items[1].Finish, want1Finish)
	}
	if items[1].Total.Amount != 480 {
		t.Errorf("item 1 Total = %v, want 480", items[1].Total.Amount)
	}
}

func TestReadTimephasedBaselineWorkNilOrEmpty(t *testing.T) {
	cal := fullTimeCalendar()
	if got := readTimephasedBaselineWork(cal, nil); got != nil {
		t.Errorf("got %v, want nil", got)
	}
	if got := readTimephasedBaselineWork(nil, make([]byte, 60)); got != nil {
		t.Errorf("got %v, want nil for a nil calendar", got)
	}
}

func TestReadTimephasedBaselineCostOneBlock(t *testing.T) {
	cal := fullTimeCalendar()
	start := time.Date(2026, 5, 4, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 0, 1)

	// Header (16 bytes) + first summary block (20 bytes, carries the start
	// timestamp at its own offset 16) + one real 20-byte block + implicit
	// trailing summary (not read: blockCount-2 stops before it).
	data := make([]byte, 16+20+20)
	putShort(data, 0, 3) // blockCount: 1 leading summary + 1 real + 1 trailing summary
	putInt(data, 32, tenthsSince(start))

	block := 16 + 20
	putDouble(data, block+8, 50000) // cumulative cost: 500.00 (hundredths of a currency unit)
	putInt(data, block+16, tenthsSince(end))

	items := readTimephasedBaselineCost(cal, data)
	if len(items) != 1 {
		t.Fatalf("got %d items, want 1", len(items))
	}
	if !items[0].Start.Equal(start) || !items[0].Finish.Equal(end) {
		t.Errorf("Start/Finish = %v/%v, want %v/%v", items[0].Start, items[0].Finish, start, end)
	}
	if items[0].Total != 500 {
		t.Errorf("Total = %v, want 500", items[0].Total)
	}
	// 500 cost over a full 24/7 day (1440 minutes): 500*60/1440 per hour.
	if want, diff := 500.0*60/1440, items[0].PerHour-500.0*60/1440; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("PerHour = %v, want %v", items[0].PerHour, want)
	}
}

func standardWeekCalendar() *project.Calendar {
	c := project.NewCalendar()
	for _, d := range []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday} {
		c.SetWorkingDay(d, true)
		c.Hours[d] = []project.TimeRange{
			{Start: 8 * time.Hour, End: 12 * time.Hour},
			{Start: 13 * time.Hour, End: 17 * time.Hour},
		}
	}
	c.SetWorkingDay(time.Saturday, false)
	c.SetWorkingDay(time.Sunday, false)
	return c
}

func putTimestamp(buf []byte, off int, t time.Time) {
	days := int(t.Truncate(24*time.Hour).Sub(epoch) / (24 * time.Hour))
	tod := t.Sub(t.Truncate(24 * time.Hour))
	tenths := int(tod / (6 * time.Second))
	binary.LittleEndian.PutUint16(buf[off:], uint16(tenths))
	binary.LittleEndian.PutUint16(buf[off+2:], uint16(days))
}

// TestReadTimephasedCompleteWorkAdditionalHours verifies MPXJ's
// TimephasedAdditionalHoursHelper logic: actual work performed on a normally
// non-working Saturday extends the temporary working calendar during decoding
// and splits cleanly into working (Fri), non-working (Sat), and working (Mon)
// spans so downstream segmentation on the original calendar stays exact.
func TestReadTimephasedCompleteWorkAdditionalHours(t *testing.T) {
	cal := standardWeekCalendar()
	fri := time.Date(2026, 5, 8, 8, 0, 0, 0, time.UTC)  // Friday 08:00
	satS := time.Date(2026, 5, 9, 9, 0, 0, 0, time.UTC) // Saturday 09:00
	satE := time.Date(2026, 5, 9, 13, 0, 0, 0, time.UTC)
	monE := time.Date(2026, 5, 11, 17, 0, 0, 0, time.UTC) // Monday 17:00

	// Regular block: 1 block covering 20h of actual work over 20h elapsed
	// (Fri 8h + Sat 4h + Mon 8h = 1200 min).
	regular := make([]byte, 36+20)
	putShort(regular, 0, 1)
	putInt(regular, 24, 1200*80)     // total elapsed = 1200 min
	putDouble(regular, 36, 1200*1000) // cum work = 1200 min
	putInt(regular, 36+16, 1200*80)   // cum elapsed = 1200 min

	// Irregular block: Saturday 09:00..13:00 (4 hours outside normal calendar).
	irregular := make([]byte, 16+8)
	putShort(irregular, 0, 1)
	putTimestamp(irregular, 16, satS)
	putTimestamp(irregular, 20, satE)

	a := &project.Assignment{Start: fri, Finish: monE, Resume: monE}
	items := readTimephasedCompleteWork(cal, a, regular, irregular)
	if len(items) != 3 {
		t.Fatalf("got %d split items, want 3 (Fri, Sat, Mon): %+v", len(items), items)
	}

	// Fri 08:00..Sat 09:00 (8h working = 480m), Sat 09:00..13:00 (4h = 240m), Sat 13:00..Mon 17:00 (8h = 480m)
	wantMins := []float64{480, 240, 480}
	var sum float64
	for i, w := range wantMins {
		sum += items[i].Total.Amount
		if math.Abs(items[i].Total.Amount-w) > 1e-6 {
			t.Errorf("item[%d] Total = %.2fm, want %.2fm (%+v)", i, items[i].Total.Amount, w, items[i])
		}
	}
	if math.Abs(sum-1200) > 1e-6 {
		t.Errorf("sum = %.2fm, want 1200m", sum)
	}

	// Segmenting by day against the ORIGINAL calendar must put 8h on Fri, 4h on Sat, 0h on Sun, 8h on Mon!
	days := project.CreateTimescaleCount(fri, 4, project.TimescaleDays, time.Monday)
	seg := project.SegmentWork(cal, items, days, project.Hours, nil)
	wantDays := []float64{8, 4, 0, 8}
	for i, w := range wantDays {
		if math.Abs(seg[i].Amount-w) > 1e-6 {
			t.Errorf("day[%d] (%s) = %.2fh, want %.2fh", i, days[i].Start.Format("Mon 2006-01-02"), seg[i].Amount, w)
		}
	}
}

func TestReadTimephasedCompleteWorkMultiDayIrregularAndClamp(t *testing.T) {
	cal := standardWeekCalendar()
	// Multi-day irregular range crossing midnight Sat 22:00 .. Sun 02:00 (4h).
	sat22 := time.Date(2026, 5, 9, 22, 0, 0, 0, time.UTC)
	sun02 := time.Date(2026, 5, 10, 2, 0, 0, 0, time.UTC)
	fri08 := time.Date(2026, 5, 8, 8, 0, 0, 0, time.UTC)
	mon12 := time.Date(2026, 5, 11, 12, 0, 0, 0, time.UTC)

	regular := make([]byte, 36+20)
	putShort(regular, 0, 1)
	putInt(regular, 24, 16*60*80)       // 16h elapsed
	putDouble(regular, 36, 16*60*1000)  // 16h work (8h Fri + 2h Sat + 2h Sun + 4h Mon)
	putInt(regular, 36+16, 16*60*80)

	irregular := make([]byte, 16+8)
	putShort(irregular, 0, 1)
	putTimestamp(irregular, 16, sat22)
	putTimestamp(irregular, 20, sun02)

	// Clamp to ActualFinish (Resume zero) at Mon 12:00.
	a := &project.Assignment{Start: fri08, Finish: time.Date(2026, 5, 12, 17, 0, 0, 0, time.UTC), ActualFinish: mon12}
	items := readTimephasedCompleteWork(cal, a, regular, irregular)
	var sum float64
	for _, it := range items {
		sum += it.Total.Amount
		if it.Finish.After(mon12) {
			t.Errorf("span finish %v exceeds ActualFinish %v", it.Finish, mon12)
		}
	}
	if math.Abs(sum-16*60) > 1e-6 {
		t.Errorf("sum = %.2fm, want 960m", sum)
	}
}

func TestReadTimephasedCompleteWorkAllZeroReturnsNil(t *testing.T) {
	cal := fullTimeCalendar()
	start := time.Date(2026, 5, 4, 8, 0, 0, 0, time.UTC)
	end := start.Add(8 * time.Hour)
	regular := make([]byte, 36+20)
	putShort(regular, 0, 1)
	putInt(regular, 24, 480*80)
	putDouble(regular, 36, 0)
	putInt(regular, 36+16, 480*80)
	if got := readTimephasedCompleteWork(cal, &project.Assignment{Start: start, Finish: end}, regular, nil); got != nil {
		t.Errorf("got %+v, want nil for all-zero actual work", got)
	}
}

func TestReadTimephasedBaselineNegativeEpsilonSentinel(t *testing.T) {
	cal := fullTimeCalendar()
	start := time.Date(2026, 5, 4, 8, 0, 0, 0, time.UTC)
	end := start.Add(8 * time.Hour)
	// MS Project writes -1e-6 (0xbeb0c6f7a0b5ed8d) in zeroed baseline blocks.
	sentinel := math.Float64frombits(0xbeb0c6f7a0b5ed8d)

	workBlob := make([]byte, 48+20)
	putShort(workBlob, 0, 3)
	putInt(workBlob, 44, tenthsSince(start))
	putDouble(workBlob, 48, sentinel)
	putInt(workBlob, 48+16, tenthsSince(end))
	if got := readTimephasedBaselineWork(cal, workBlob); got != nil {
		t.Errorf("baseline work with -1e-6 sentinel = %+v, want nil", got)
	}

	costBlob := make([]byte, 36+20)
	putShort(costBlob, 0, 3)
	putInt(costBlob, 32, tenthsSince(start))
	putDouble(costBlob, 36+8, sentinel)
	putInt(costBlob, 36+16, tenthsSince(end))
	if got := readTimephasedBaselineCost(cal, costBlob); got != nil {
		t.Errorf("baseline cost with -1e-6 sentinel = %+v, want nil", got)
	}
}

func TestReadAssignmentBaselineEmptyPlaceholderReturnsNil(t *testing.T) {
	zero8 := make([]byte, 8)
	na4 := []byte{0xff, 0xff, 0xff, 0xff}
	start := time.Date(2026, 5, 4, 8, 0, 0, 0, time.UTC)
	ts4 := make([]byte, 4)
	putTimestamp(ts4, 0, start)
	work8 := make([]byte, 8)
	putDouble(work8, 0, 8*60000) // 8h

	k := assignmentNumberedBaselineVarKeys[1]
	vd := varDataOf(t, map[[2]int][]byte{
		// UID 1: cleared/unset baseline placeholder (N/A dates + zero work/cost).
		{1, k.start}: na4, {1, k.finish}: na4, {1, k.work}: zero8, {1, k.cost}: zero8,
		// UID 2: milestone baseline (valid dates, zero work/cost).
		{2, k.start}: ts4, {2, k.finish}: ts4, {2, k.work}: zero8, {2, k.cost}: zero8,
		// UID 3: real baseline with work.
		{3, k.start}: ts4, {3, k.finish}: ts4, {3, k.work}: work8, {3, k.cost}: zero8,
	})

	if got := readAssignmentBaseline(vd, 1, k); got != nil {
		t.Errorf("cleared placeholder baseline = %+v, want nil", got)
	}
	if got := readAssignmentBaseline(vd, 2, k); got == nil || !got.Start.Equal(start) {
		t.Errorf("milestone baseline = %+v, want Start=%v", got, start)
	}
	if got := readAssignmentBaseline(vd, 3, k); got == nil || got.Work.Amount != 8 {
		t.Errorf("real baseline = %+v, want Work=8h", got)
	}
}

func TestFlatRemainingTimephasedWorkPartialProgress(t *testing.T) {
	cal := standardWeekCalendar()
	mon := time.Date(2026, 5, 4, 8, 0, 0, 0, time.UTC)
	wed := time.Date(2026, 5, 6, 8, 0, 0, 0, time.UTC)
	fri := time.Date(2026, 5, 8, 17, 0, 0, 0, time.UTC)

	pf := project.New()
	pf.DefaultCalendar = cal
	task := &project.Task{UniqueID: 1, Duration: project.Duration{Amount: 5, Units: project.Days}, Start: mon, Finish: fri, ActualStart: mon}
	pf.AddTask(task)
	res := &project.Resource{UniqueID: 2, Type: project.WorkResource}
	pf.AddResource(res)

	// Actual work blob has 16h (Mon-Tue); planned blob is absent (nil), yet
	// RemainingWork is 24h (Wed-Fri starting at Resume).
	actualBlob := make([]byte, 36+20)
	putShort(actualBlob, 0, 1)
	putInt(actualBlob, 24, 16*60*80)
	putDouble(actualBlob, 36, 16*60*1000)
	putInt(actualBlob, 36+16, 16*60*80)

	// Also test EditableActualCosts decoding (key 144).
	costBlob := make([]byte, 36+20)
	putShort(costBlob, 0, 3)
	putInt(costBlob, 32, tenthsSince(mon))
	putDouble(costBlob, 36+8, 120000) // 1200.00
	putInt(costBlob, 36+16, tenthsSince(time.Date(2026, 5, 5, 17, 0, 0, 0, time.UTC)))

	vd := varDataOf(t, map[[2]int][]byte{
		{10, assignmentTimephasedActualWorkVarType}: actualBlob,
		{10, assignmentTimephasedActualCostVarType}: costBlob,
	})

	a := &project.Assignment{
		UniqueID:         10,
		TaskUniqueID:     1,
		ResourceUniqueID: 2,
		Units:            100,
		Start:            mon,
		Finish:           fri,
		Resume:           wed,
		Work:             project.Duration{Amount: 40, Units: project.Hours},
		ActualWork:       project.Duration{Amount: 16, Units: project.Hours},
		RemainingWork:    project.Duration{Amount: 24, Units: project.Hours},
	}

	pf.Properties.EditableActualCosts = true
	readAssignmentTimephased(&readContext{}, pf, a, task, vd)

	if len(a.TimephasedActualWork) != 1 || math.Abs(a.TimephasedActualWork[0].Total.Amount-16*60) > 1e-6 {
		t.Fatalf("TimephasedActualWork = %+v, want 1 span of 960m", a.TimephasedActualWork)
	}
	if len(a.TimephasedWork) != 1 {
		t.Fatalf("TimephasedWork = %+v, want 1 synthesized remaining span", a.TimephasedWork)
	}
	if !a.TimephasedWork[0].Start.Equal(wed) || !a.TimephasedWork[0].Finish.Equal(fri) || math.Abs(a.TimephasedWork[0].Total.Amount-24*60) > 1e-6 {
		t.Errorf("synthesized remaining span = %+v, want %v..%v 1440m", a.TimephasedWork[0], wed, fri)
	}
	if len(a.TimephasedActualCost) != 1 || math.Abs(a.TimephasedActualCost[0].Total-1200) > 1e-6 {
		t.Errorf("TimephasedActualCost = %+v, want 1200", a.TimephasedActualCost)
	}
}
