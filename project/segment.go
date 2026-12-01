// Authored By: TinToSer (github.com/tintoser)
// Developed by: Claude Sonnet

package project

import (
	"sort"
	"time"
)

// SegmentWork distributes raw TimephasedWork spans across ordered,
// non-overlapping DateRange buckets using cal's working periods, returning one
// Duration (in targetUnits) per bucket. Mirrors MPXJ's TimephasedUtility.segmentWork.
//
// Behaviour:
//   - A span that falls entirely inside a single bucket contributes its full
//     Total directly without scanning calendar days.
//   - A span crossing multiple buckets is distributed in proportion to
//     cal.WorkMinutesBetween(overlap) so working days, weekends, holidays and
//     work weeks are respected, while preserving the span's exact Total across
//     its buckets.
//   - A non-working span (e.g. actual work performed on a weekend or holiday,
//     where cal.WorkMinutesBetween(span.Start, span.Finish) == 0, or when cal
//     is nil) is distributed proportionally by elapsed wall-clock time.
//   - A zero-length span (Start == Finish) with non-zero Total is attributed
//     to the bucket containing Start (or the final bucket if Start == last.End).
func SegmentWork(cal *Calendar, spans []TimephasedWork, ranges []DateRange, targetUnits TimeUnit, props *Properties) []Duration {
	n := len(ranges)
	if n == 0 {
		return nil
	}
	hours := segmentWorkHours(cal, spans, ranges, props)
	out := make([]Duration, n)
	for i, h := range hours {
		if h == 0 {
			out[i] = Duration{Units: targetUnits}
		} else {
			out[i] = Duration{Amount: h, Units: Hours}.Convert(targetUnits, props)
		}
	}
	return out
}

func segmentWorkHours(cal *Calendar, spans []TimephasedWork, ranges []DateRange, props *Properties) []float64 {
	n := len(ranges)
	out := make([]float64, n)
	if n == 0 || len(spans) == 0 {
		return out
	}

	firstStart := ranges[0].Start
	lastEnd := ranges[n-1].End

	for _, sp := range spans {
		if sp.Start.IsZero() || sp.Finish.IsZero() {
			continue
		}
		totalHours := sp.Total.Hours(props)
		perHour := sp.PerHour.Hours(props)
		if totalHours == 0 && perHour == 0 {
			continue
		}

		// Zero-length span with non-zero work (MS Project special case).
		if !sp.Finish.After(sp.Start) {
			if totalHours != 0 {
				if idx := bucketForInstant(ranges, sp.Start); idx >= 0 {
					out[idx] += totalHours
				}
			}
			continue
		}

		// Skip spans completely outside the requested timescale.
		if !sp.Finish.After(firstStart) || !sp.Start.Before(lastEnd) {
			continue
		}

		// Find first bucket whose End > sp.Start.
		idx := sort.Search(n, func(i int) bool {
			return ranges[i].End.After(sp.Start)
		})
		if idx >= n {
			continue
		}

		// Fast path: span lies completely inside a single bucket.
		if !sp.Start.Before(ranges[idx].Start) && !sp.Finish.After(ranges[idx].End) {
			if totalHours != 0 {
				out[idx] += totalHours
			} else if perHour != 0 {
				out[idx] += spanDurationHours(cal, sp.Start, sp.Finish) * perHour
			}
			continue
		}

		// Span crosses multiple buckets (or extends beyond ranges).
		var spanWorkMin float64
		if cal != nil {
			spanWorkMin = cal.WorkMinutesBetween(sp.Start, sp.Finish)
		}
		useCalendar := cal != nil && spanWorkMin > 0
		spanElapsedSec := sp.Finish.Sub(sp.Start).Seconds()

		for i := idx; i < n && ranges[i].Start.Before(sp.Finish); i++ {
			os := sp.Start
			if ranges[i].Start.After(os) {
				os = ranges[i].Start
			}
			oe := sp.Finish
			if ranges[i].End.Before(oe) {
				oe = ranges[i].End
			}
			if !oe.After(os) {
				continue
			}

			if useCalendar {
				ovMin := cal.WorkMinutesBetween(os, oe)
				if ovMin == 0 {
					continue
				}
				if totalHours != 0 {
					out[i] += totalHours * (ovMin / spanWorkMin)
				} else {
					out[i] += perHour * (ovMin / 60.0)
				}
			} else {
				ovSec := oe.Sub(os).Seconds()
				if ovSec <= 0 {
					continue
				}
				if totalHours != 0 && spanElapsedSec > 0 {
					out[i] += totalHours * (ovSec / spanElapsedSec)
				} else {
					out[i] += perHour * (ovSec / 3600.0)
				}
			}
		}
	}

	return out
}

// SegmentCost distributes raw TimephasedCost spans across ordered,
// non-overlapping DateRange buckets using cal's working periods, returning one
// currency amount per bucket. Mirrors MPXJ's TimephasedUtility.segmentCost.
func SegmentCost(cal *Calendar, spans []TimephasedCost, ranges []DateRange) []float64 {
	n := len(ranges)
	if n == 0 {
		return nil
	}
	out := make([]float64, n)
	if len(spans) == 0 {
		return out
	}

	firstStart := ranges[0].Start
	lastEnd := ranges[n-1].End

	for _, sp := range spans {
		if sp.Start.IsZero() || sp.Finish.IsZero() {
			continue
		}
		if sp.Total == 0 && sp.PerHour == 0 {
			continue
		}

		if !sp.Finish.After(sp.Start) {
			if sp.Total != 0 {
				if idx := bucketForInstant(ranges, sp.Start); idx >= 0 {
					out[idx] += sp.Total
				}
			}
			continue
		}

		if !sp.Finish.After(firstStart) || !sp.Start.Before(lastEnd) {
			continue
		}

		idx := sort.Search(n, func(i int) bool {
			return ranges[i].End.After(sp.Start)
		})
		if idx >= n {
			continue
		}

		if !sp.Start.Before(ranges[idx].Start) && !sp.Finish.After(ranges[idx].End) {
			if sp.Total != 0 {
				out[idx] += sp.Total
			} else if sp.PerHour != 0 {
				out[idx] += spanDurationHours(cal, sp.Start, sp.Finish) * sp.PerHour
			}
			continue
		}

		var spanWorkMin float64
		if cal != nil {
			spanWorkMin = cal.WorkMinutesBetween(sp.Start, sp.Finish)
		}
		useCalendar := cal != nil && spanWorkMin > 0
		spanElapsedSec := sp.Finish.Sub(sp.Start).Seconds()

		for i := idx; i < n && ranges[i].Start.Before(sp.Finish); i++ {
			os := sp.Start
			if ranges[i].Start.After(os) {
				os = ranges[i].Start
			}
			oe := sp.Finish
			if ranges[i].End.Before(oe) {
				oe = ranges[i].End
			}
			if !oe.After(os) {
				continue
			}

			if useCalendar {
				ovMin := cal.WorkMinutesBetween(os, oe)
				if ovMin == 0 {
					continue
				}
				if sp.Total != 0 {
					out[i] += sp.Total * (ovMin / spanWorkMin)
				} else {
					out[i] += sp.PerHour * (ovMin / 60.0)
				}
			} else {
				ovSec := oe.Sub(os).Seconds()
				if ovSec <= 0 {
					continue
				}
				if sp.Total != 0 && spanElapsedSec > 0 {
					out[i] += sp.Total * (ovSec / spanElapsedSec)
				} else {
					out[i] += sp.PerHour * (ovSec / 3600.0)
				}
			}
		}
	}

	return out
}

// AddDurations returns the element-wise sum of a and b, expressed in the units
// of a (or b if a is empty), using props for unit conversion when needed.
func AddDurations(a, b []Duration, props *Properties) []Duration {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	out := make([]Duration, n)
	for i := 0; i < n; i++ {
		u := a[i].Units
		out[i] = Duration{
			Amount: a[i].Amount + b[i].Convert(u, props).Amount,
			Units:  u,
		}
	}
	return out
}

// AddFloats returns the element-wise sum of a and b.
func AddFloats(a, b []float64) []float64 {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	out := make([]float64, n)
	for i := 0; i < n; i++ {
		out[i] = a[i] + b[i]
	}
	return out
}

// bucketForInstant locates the bucket in ranges containing t (half-open
// [Start, End), plus inclusive of the very last bucket's End for finish-aligned
// timestamps). Returns -1 if t lies outside all buckets.
func bucketForInstant(ranges []DateRange, t time.Time) int {
	n := len(ranges)
	if n == 0 || t.IsZero() {
		return -1
	}
	idx := sort.Search(n, func(i int) bool {
		return ranges[i].End.After(t)
	})
	if idx < n && !t.Before(ranges[idx].Start) {
		return idx
	}
	// If t equals the final bucket's End (e.g., midnight boundary), attribute to
	// the last bucket matching MS Project's convention.
	if t.Equal(ranges[n-1].End) {
		return n - 1
	}
	return -1
}

// bucketForEnd locates the bucket owning a finish timestamp t. Because buckets
// are half-open [Start, End), a finish timestamp falling exactly on a boundary
// (e.g. 2026-02-01 00:00) belongs to the preceding bucket [Jan 1, Feb 1).
func bucketForEnd(ranges []DateRange, t time.Time) int {
	n := len(ranges)
	if n == 0 || t.IsZero() {
		return -1
	}
	idx := sort.Search(n, func(i int) bool {
		return !ranges[i].End.Before(t)
	})
	if idx < n && t.After(ranges[idx].Start) {
		return idx
	}
	if idx == 0 && t.Equal(ranges[0].Start) {
		return 0
	}
	return -1
}

func spanDurationHours(cal *Calendar, start, finish time.Time) float64 {
	if cal != nil {
		if m := cal.WorkMinutesBetween(start, finish); m > 0 {
			return m / 60.0
		}
	}
	return finish.Sub(start).Hours()
}
