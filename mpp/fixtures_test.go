package mpp_test

import (
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/tintoser/mppgo/mpp"
	"github.com/tintoser/mppgo/project"
)

// readEachFixture runs check against every MPP file in ../testdata. Like
// sampleFile, these are real-world files that are never committed, so the
// test skips when none are present.
func readEachFixture(t *testing.T, check func(t *testing.T, pf *project.File)) {
	t.Helper()
	paths, _ := filepath.Glob("../testdata/*.mpp")
	if len(paths) == 0 {
		t.Skip("no MPP fixtures in ../testdata")
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			pf, err := mpp.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			check(t, pf)
		})
	}
}

// Every task, summary tasks included, carries the Start/Finish MS Project
// shows; a summary task spans its active children exactly; and every
// assignment falls within its task. Reading Start/Finish from the secondary
// Fixed2Data copy left them blank for summary tasks, and for every task in
// some files.
func TestReadFixtureTaskDates(t *testing.T) {
	readEachFixture(t, func(t *testing.T, pf *project.File) {
		for _, task := range pf.Tasks {
			if task.Start.IsZero() || task.Finish.IsZero() {
				t.Errorf("task %d %q: Start/Finish missing", task.UniqueID, task.Name)
			} else if task.Finish.Before(task.Start) {
				t.Errorf("task %d %q: Finish %v before Start %v", task.UniqueID, task.Name, task.Finish, task.Start)
			}
		}
		for _, parent := range pf.Tasks {
			if !parent.Summary {
				continue
			}
			var first, last time.Time
			for _, child := range pf.Tasks {
				if child.ParentUniqueID != parent.UniqueID || child.Inactive {
					continue
				}
				if first.IsZero() || child.Start.Before(first) {
					first = child.Start
				}
				if child.Finish.After(last) {
					last = child.Finish
				}
			}
			if !first.IsZero() && (!parent.Start.Equal(first) || !parent.Finish.Equal(last)) {
				t.Errorf("summary %d %q spans %v..%v, children span %v..%v", parent.UniqueID, parent.Name, parent.Start, parent.Finish, first, last)
			}
		}
		for _, a := range pf.Assignments {
			task := pf.TaskByID(a.TaskUniqueID)
			if task != nil && (a.Start.Before(task.Start) || a.Finish.After(task.Finish)) {
				t.Errorf("assignment %d %v..%v lies outside task %d %v..%v", a.UniqueID, a.Start, a.Finish, task.UniqueID, task.Start, task.Finish)
			}
		}
	})
}

// A yearly holiday is stored as its first and last occurrence. Reading that
// pair as one continuous exception made every day of the intervening
// decades non-working.
func TestReadFixtureRecurringHolidays(t *testing.T) {
	readEachFixture(t, func(t *testing.T, pf *project.File) {
		cal := pf.CalendarByName("Standard_BaWü_Feiertage_5_Tage_Woche")
		if cal == nil {
			t.Skip("fixture has no recurring-holiday calendar")
		}
		for day, working := range map[string]bool{
			"2026-01-01": false, // Neujahr, a yearly exception
			"2026-03-10": true,  // an ordinary Tuesday
			"2030-05-01": false, // Tag der Arbeit
			"2030-05-02": true,
			"2026-12-28": false, // Weihnachtsferien 2026, a genuine multi-day range
		} {
			d, _ := time.Parse("2006-01-02", day)
			if got := cal.WorkingOn(d); got != working {
				t.Errorf("WorkingOn(%s) = %v, want %v", day, got, working)
			}
		}
	})
}

// Actual-work timephased data sums to the assignment's actual work, and
// planned data to what remains (or to all of its work when nothing is
// done yet).
func TestReadFixtureTimephasedTotals(t *testing.T) {
	readEachFixture(t, func(t *testing.T, pf *project.File) {
		sum := func(spans []project.TimephasedWork) float64 {
			var hours float64
			for _, s := range spans {
				hours += s.Total.Amount / 60
			}
			return hours
		}
		for _, a := range pf.Assignments {
			if len(a.TimephasedActualWork) != 0 {
				if got := sum(a.TimephasedActualWork); math.Abs(got-a.ActualWork.Amount) > 0.05 {
					t.Errorf("assignment %d: actual timephased work %.2fh, ActualWork %.2fh", a.UniqueID, got, a.ActualWork.Amount)
				}
			}
			if len(a.TimephasedWork) != 0 {
				want := a.Work.Amount
				if len(a.TimephasedActualWork) != 0 {
					want = a.RemainingWork.Amount
				}
				if got := sum(a.TimephasedWork); math.Abs(got-want) > 0.05 {
					t.Errorf("assignment %d: planned timephased work %.2fh, want %.2fh", a.UniqueID, got, want)
				}
			}
		}
	})
}

// The decoded field map and the typed fields describe the same task, and
// the project summary task rolls up the top-level tasks.
func TestReadFixtureFieldsAndSummary(t *testing.T) {
	readEachFixture(t, func(t *testing.T, pf *project.File) {
		for _, task := range pf.Tasks {
			if task.Fields["Name"] != task.Name || task.Fields["UniqueID"] != task.UniqueID {
				t.Fatalf("task %d: Fields disagree with typed fields", task.UniqueID)
			}
			if d, _ := task.Fields["Start"].(time.Time); !d.Equal(task.Start) {
				t.Fatalf("task %d: Fields[Start] %v, Start %v", task.UniqueID, d, task.Start)
			}
		}
		summary := pf.ProjectSummaryTask
		if summary == nil {
			t.Fatal("no project summary task")
		}
		var work float64
		for _, task := range pf.Tasks {
			if task.ParentUniqueID == 0 {
				work += task.Work.Amount
			}
		}
		if math.Abs(summary.Work.Amount-work) > 0.05 {
			t.Errorf("summary work %.2fh, top-level tasks %.2fh", summary.Work.Amount, work)
		}
	})
}

// Cleared or unset baselines must not appear as all-zero structs on tasks,
// resources, or assignments.
func TestReadFixtureBaselinesNonEmpty(t *testing.T) {
	isEmpty := func(b *project.Baseline) bool {
		return b.Start.IsZero() && b.Finish.IsZero() && b.Duration.Amount == 0 && b.Work.Amount == 0 && b.Cost == 0 && b.FixedCost == 0
	}
	readEachFixture(t, func(t *testing.T, pf *project.File) {
		for _, task := range pf.Tasks {
			if task.Baseline != nil && isEmpty(task.Baseline) {
				t.Errorf("task %d: empty Baseline0", task.UniqueID)
			}
			for n, b := range task.Baselines {
				if b == nil || isEmpty(b) {
					t.Errorf("task %d: empty Baselines[%d]", task.UniqueID, n)
				}
			}
		}
		for _, r := range pf.Resources {
			if r.Baseline != nil && isEmpty(r.Baseline) {
				t.Errorf("resource %d: empty Baseline0", r.UniqueID)
			}
			for n, b := range r.Baselines {
				if b == nil || isEmpty(b) {
					t.Errorf("resource %d: empty Baselines[%d]", r.UniqueID, n)
				}
			}
		}
		for _, a := range pf.Assignments {
			if a.Baseline != nil && isEmpty(a.Baseline) {
				t.Errorf("assignment %d: empty Baseline0", a.UniqueID)
			}
			for n, b := range a.Baselines {
				if b == nil || isEmpty(b) {
					t.Errorf("assignment %d: empty Baselines[%d]", a.UniqueID, n)
				}
			}
		}
	})
}

// Monthly S-curves reconcile with the fixture's leaf task/assignment totals
// across work and duration weighting, and every assignment's monthly work
// sums to its total work.
func TestReadFixtureSCurveReconciles(t *testing.T) {
	readEachFixture(t, func(t *testing.T, pf *project.File) {
		// Pick the baseline index that carries assignment baseline work, if any.
		blIdx := 0
		for n := 0; n <= 10; n++ {
			for _, a := range pf.Assignments {
				if len(a.TimephasedBaselineWork[n]) > 0 {
					blIdx = n
					break
				}
			}
		}

		scWork := pf.SCurve(project.SCurveOptions{Weight: project.WeightWork, Baseline: blIdx})
		scDur := pf.SCurve(project.SCurveOptions{Weight: project.WeightDuration, Baseline: blIdx})
		if len(scWork) == 0 || len(scDur) == 0 {
			t.Fatal("SCurve returned empty slice")
		}

		var wantWork, wantActual, wantBLWork, wantDur float64
		for _, task := range pf.Tasks {
			if task.Inactive || task.Summary {
				continue
			}
			wantDur += task.Duration.Hours(pf.Properties)
			assns := pf.TaskAssignments(task.UniqueID)
			if len(assns) > 0 {
				for _, a := range assns {
					wantWork += a.Work.Hours(pf.Properties)
					wantActual += a.ActualWork.Hours(pf.Properties)
					b := a.Baseline
					if blIdx > 0 {
						b = a.Baselines[blIdx]
					}
					if b != nil {
						wantBLWork += b.Work.Hours(pf.Properties)
					}
				}
			} else {
				wantWork += task.Work.Hours(pf.Properties)
				wantActual += task.ActualWork.Hours(pf.Properties)
			}
		}

		lastW := scWork[len(scWork)-1]
		if math.Abs(lastW.CumulativePlanned-wantWork) > 0.5 {
			t.Errorf("SCurve Work Planned=%.2fh, want %.2fh", lastW.CumulativePlanned, wantWork)
		}
		if math.Abs(lastW.CumulativeActual-wantActual) > 0.5 {
			t.Errorf("SCurve Work Actual=%.2fh, want %.2fh", lastW.CumulativeActual, wantActual)
		}
		if math.Abs(lastW.CumulativeBaseline-wantBLWork) > 0.5 {
			t.Errorf("SCurve Work Baseline[%d]=%.2fh, want %.2fh", blIdx, lastW.CumulativeBaseline, wantBLWork)
		}
		if math.Abs(lastW.CumulativeLate-lastW.CumulativePlanned) > 0.5 {
			t.Errorf("SCurve Work Late=%.2fh != Planned=%.2fh", lastW.CumulativeLate, lastW.CumulativePlanned)
		}

		lastD := scDur[len(scDur)-1]
		if math.Abs(lastD.CumulativePlanned-wantDur) > 0.5 {
			t.Errorf("SCurve Duration Planned=%.2fh, want %.2fh", lastD.CumulativePlanned, wantDur)
		}

		for _, a := range pf.Assignments {
			task := pf.TaskByID(a.TaskUniqueID)
			if task == nil || task.Inactive || task.Duration.Amount == 0 {
				continue
			}
			monthly := pf.AssignmentMonthlyWork(a, blIdx)
			if len(monthly) == 0 {
				if a.Work.Amount > 0 {
					t.Errorf("assignment %d: empty monthly work for Work=%.2fh", a.UniqueID, a.Work.Amount)
				}
				continue
			}
			last := monthly[len(monthly)-1]
			if math.Abs(last.CumulativePlanned-a.Work.Hours(pf.Properties)) > 0.05 {
				t.Errorf("assignment %d: monthly Planned=%.2fh, want %.2fh", a.UniqueID, last.CumulativePlanned, a.Work.Hours(pf.Properties))
			}
			if math.Abs(last.CumulativeActual-a.ActualWork.Hours(pf.Properties)) > 0.05 {
				t.Errorf("assignment %d: monthly Actual=%.2fh, want %.2fh", a.UniqueID, last.CumulativeActual, a.ActualWork.Hours(pf.Properties))
			}
		}
	})
}
