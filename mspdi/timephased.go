package mspdi

import (
	"math"
	"strconv"

	"github.com/tintoser/mppgo/project"
)

type xmlTimephasedData struct {
	Type   int         `xml:"Type"`
	UID    int         `xml:"UID"`
	Start  xmlDateTime `xml:"Start"`
	Finish xmlDateTime `xml:"Finish"`
	Unit   int         `xml:"Unit"`
	Value  string      `xml:"Value"`
}

func readTimephased(file *project.File, assignments *xmlAssignments, scale durationScale) {
	if assignments == nil {
		return
	}
	byID := make(map[int]*project.Assignment)
	for _, assignment := range file.Assignments {
		byID[assignment.UniqueID] = assignment
	}
	baselineCal := file.BaselineCalendar()
	for _, value := range assignments.Assignment {
		assignment := byID[value.UID]
		if assignment == nil {
			continue
		}
		assnCal := file.AssignmentCalendar(assignment)
		for _, span := range value.Timephased {
			assignment.RawTimephased = append(assignment.RawTimephased, project.TimephasedData{
				Type: span.Type, UID: span.UID, Start: span.Start.Time, Finish: span.Finish.Time, Unit: span.Unit, Value: span.Value})
			if !span.Start.Valid || !span.Finish.Valid || span.Finish.Time.Before(span.Start.Time) {
				continue
			}
			baseline, cost, isBaseline, supported := timephasedKind(span.Type)
			if !supported {
				continue
			}
			if span.Type == 6 && (file.Properties == nil || !file.Properties.EditableActualCosts) {
				continue
			}
			cal := assnCal
			if isBaseline && baselineCal != nil {
				cal = baselineCal
			}
			elapsedMinutes := span.Finish.Time.Sub(span.Start.Time).Minutes()
			calMinutes := elapsedMinutes
			if cal != nil {
				calMinutes = cal.WorkMinutesBetween(span.Start.Time, span.Finish.Time)
			}
			rateMinutes := calMinutes
			if rateMinutes == 0 {
				rateMinutes = elapsedMinutes
			}
			if cost {
				number, err := strconv.ParseFloat(span.Value, 64)
				if err != nil || math.IsInf(number, 0) || math.IsNaN(number) {
					continue
				}
				period := project.TimephasedCost{Start: span.Start.Time, Finish: span.Finish.Time, Total: number}
				if rateMinutes > 0 {
					period.PerHour = number / (rateMinutes / 60)
				}
				if span.Type == 6 {
					assignment.TimephasedActualCost = append(assignment.TimephasedActualCost, period)
					continue
				}
				if assignment.TimephasedBaselineCost == nil {
					assignment.TimephasedBaselineCost = make(map[int][]project.TimephasedCost)
				}
				assignment.TimephasedBaselineCost[baseline] = append(assignment.TimephasedBaselineCost[baseline], period)
				continue
			}
			work, ok := parseDuration(scale, span.Value, project.Hours)
			if !ok {
				continue
			}
			if work.Amount == 0 && cal != nil && calMinutes == 0 {
				continue
			}
			period := project.TimephasedWork{Start: span.Start.Time, Finish: span.Finish.Time, Total: work, PerHour: project.Duration{Units: project.Hours}}
			if rateMinutes > 0 {
				period.PerHour.Amount = work.Amount / (rateMinutes / 60)
			}
			switch span.Type {
			case 1:
				assignment.TimephasedWork = append(assignment.TimephasedWork, period)
			case 2:
				assignment.TimephasedActualWork = append(assignment.TimephasedActualWork, period)
			case 3:
				assignment.TimephasedActualOvertimeWork = append(assignment.TimephasedActualOvertimeWork, period)
			default:
				if assignment.TimephasedBaselineWork == nil {
					assignment.TimephasedBaselineWork = make(map[int][]project.TimephasedWork)
				}
				assignment.TimephasedBaselineWork[baseline] = append(assignment.TimephasedBaselineWork[baseline], period)
			}
		}
	}
}

func readTaskTimephased(file *project.File, tasks *xmlTasks, scale durationScale) {
	if tasks == nil {
		return
	}
	baselineCal := file.BaselineCalendar()
	for _, value := range tasks.Task {
		if len(value.Timephased) == 0 {
			continue
		}
		var task *project.Task
		if value.UID == 0 {
			task = file.ProjectSummaryTask
		} else {
			task = file.TaskByID(value.UID)
		}
		if task == nil {
			continue
		}
		cal := baselineCal
		if cal == nil {
			cal = file.TaskCalendar(task)
		}
		for _, span := range value.Timephased {
			if !span.Start.Valid || !span.Finish.Valid || span.Finish.Time.Before(span.Start.Time) {
				continue
			}
			baseline, cost, isBaseline, supported := timephasedKind(span.Type)
			if !supported || !isBaseline {
				continue
			}
			elapsedMinutes := span.Finish.Time.Sub(span.Start.Time).Minutes()
			calMinutes := elapsedMinutes
			if cal != nil {
				calMinutes = cal.WorkMinutesBetween(span.Start.Time, span.Finish.Time)
			}
			rateMinutes := calMinutes
			if rateMinutes == 0 {
				rateMinutes = elapsedMinutes
			}
			if cost {
				number, err := strconv.ParseFloat(span.Value, 64)
				if err != nil || math.IsInf(number, 0) || math.IsNaN(number) {
					continue
				}
				period := project.TimephasedCost{Start: span.Start.Time, Finish: span.Finish.Time, Total: number}
				if rateMinutes > 0 {
					period.PerHour = number / (rateMinutes / 60)
				}
				if task.TimephasedBaselineCost == nil {
					task.TimephasedBaselineCost = make(map[int][]project.TimephasedCost)
				}
				task.TimephasedBaselineCost[baseline] = append(task.TimephasedBaselineCost[baseline], period)
				continue
			}
			work, ok := parseDuration(scale, span.Value, project.Hours)
			if !ok {
				continue
			}
			if work.Amount == 0 && cal != nil && calMinutes == 0 {
				continue
			}
			period := project.TimephasedWork{Start: span.Start.Time, Finish: span.Finish.Time, Total: work, PerHour: project.Duration{Units: project.Hours}}
			if rateMinutes > 0 {
				period.PerHour.Amount = work.Amount / (rateMinutes / 60)
			}
			if task.TimephasedBaselineWork == nil {
				task.TimephasedBaselineWork = make(map[int][]project.TimephasedWork)
			}
			task.TimephasedBaselineWork[baseline] = append(task.TimephasedBaselineWork[baseline], period)
		}
	}
}

func timephasedKind(kind int) (baseline int, cost bool, isBaseline bool, supported bool) {
	switch kind {
	case 1, 2, 3:
		return 0, false, false, true
	case 4:
		return 0, false, true, true
	case 5:
		return 0, true, true, true
	case 6:
		return 0, true, false, true
	}
	if kind >= 16 && kind <= 71 {
		position := (kind - 16) % 6
		if position <= 1 {
			return (kind-16)/6 + 1, position == 1, true, true
		}
	}
	return 0, false, false, false
}

func writeTimephased(assignment *project.Assignment, scale durationScale) []xmlTimephasedData {
	var result []xmlTimephasedData
	if len(assignment.RawTimephased) != 0 {
		for _, span := range assignment.RawTimephased {
			result = append(result, xmlTimephasedData{Type: span.Type, UID: span.UID, Start: writeDate(span.Start),
				Finish: writeDate(span.Finish), Unit: span.Unit, Value: span.Value})
		}
		return result
	}
	work := func(kind int, spans []project.TimephasedWork) {
		for _, span := range spans {
			result = append(result, xmlTimephasedData{Type: kind, UID: assignment.UniqueID,
				Start: writeDate(span.Start), Finish: writeDate(span.Finish), Unit: 2, Value: writeDuration(span.Total, scale)})
		}
	}
	work(1, assignment.TimephasedWork)
	work(2, assignment.TimephasedActualWork)
	work(3, assignment.TimephasedActualOvertimeWork)
	for _, span := range assignment.TimephasedActualCost {
		result = append(result, xmlTimephasedData{Type: 6, UID: assignment.UniqueID,
			Start: writeDate(span.Start), Finish: writeDate(span.Finish), Unit: 2, Value: strconv.FormatFloat(span.Total, 'f', -1, 64)})
	}
	for baseline := 0; baseline <= 10; baseline++ {
		workType, costType := 4, 5
		if baseline > 0 {
			workType = 16 + (baseline-1)*6
			costType = workType + 1
		}
		work(workType, assignment.TimephasedBaselineWork[baseline])
		for _, span := range assignment.TimephasedBaselineCost[baseline] {
			result = append(result, xmlTimephasedData{Type: costType, UID: assignment.UniqueID,
				Start: writeDate(span.Start), Finish: writeDate(span.Finish), Unit: 2, Value: strconv.FormatFloat(span.Total, 'f', -1, 64)})
		}
	}
	return result
}

func writeTaskTimephased(task *project.Task, scale durationScale) []xmlTimephasedData {
	var result []xmlTimephasedData
	for baseline := 0; baseline <= 10; baseline++ {
		workType, costType := 4, 5
		if baseline > 0 {
			workType = 16 + (baseline-1)*6
			costType = workType + 1
		}
		for _, span := range task.TimephasedBaselineWork[baseline] {
			result = append(result, xmlTimephasedData{Type: workType, UID: task.UniqueID,
				Start: writeDate(span.Start), Finish: writeDate(span.Finish), Unit: 2, Value: writeDuration(span.Total, scale)})
		}
		for _, span := range task.TimephasedBaselineCost[baseline] {
			result = append(result, xmlTimephasedData{Type: costType, UID: task.UniqueID,
				Start: writeDate(span.Start), Finish: writeDate(span.Finish), Unit: 2, Value: strconv.FormatFloat(span.Total, 'f', -1, 64)})
		}
	}
	return result
}
