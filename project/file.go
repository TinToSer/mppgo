// Authored By: TinToSer (github.com/tintoser)
// Developed by: Claude Sonnet

// Package project is the format-agnostic core data model — the Go
// equivalent of MPXJ's org.mpxj root package. MPP and MSPDI readers and
// writers both target this model.
package project

// File is a parsed project file: properties, calendars, tasks, resources,
// and assignments.
type File struct {
	Properties  *Properties
	Calendars   []*Calendar
	Tasks       []*Task
	Resources   []*Resource
	Assignments []*Assignment

	// Relations holds every task dependency in the file. The same values
	// are also reachable per-task through Task.Predecessors/Successors.
	Relations []*Relation

	CustomFieldAliases map[int]string

	// ProjectSummaryTask is the hidden task MS Project keeps at unique ID 0,
	// carrying the project-wide rollups (dates, work, cost, progress). It
	// is not one of Tasks. Nil if the file has none.
	ProjectSummaryTask *Task

	// DefaultCalendar is the project's default calendar, if it could be
	// identified.
	DefaultCalendar *Calendar

	// ResourceCalendars maps a resource unique ID to that resource's
	// calendar. Populated by the MPP reader ahead of resource support, so
	// the link survives once resources are read.
	ResourceCalendars map[int]*Calendar

	calendarsByID map[int]*Calendar
	tasksByID     map[int]*Task
	resourcesByID map[int]*Resource
}

// New creates an empty project File.
func New() *File {
	return &File{
		Properties:        &Properties{},
		ResourceCalendars: make(map[int]*Calendar),
		calendarsByID:     make(map[int]*Calendar),
		tasksByID:         make(map[int]*Task),
		resourcesByID:     make(map[int]*Resource),
	}
}

// AddCalendar registers a calendar, indexing it by UniqueID.
func (f *File) AddCalendar(c *Calendar) {
	f.Calendars = append(f.Calendars, c)
	if c.UniqueID != 0 {
		f.calendarsByID[c.UniqueID] = c
	}
}

// AddTask registers a task, indexing it by UniqueID.
func (f *File) AddTask(t *Task) {
	f.Tasks = append(f.Tasks, t)
	if t.UniqueID != 0 {
		f.tasksByID[t.UniqueID] = t
	}
}

// AddResource registers a resource, indexing it by UniqueID.
func (f *File) AddResource(r *Resource) {
	f.Resources = append(f.Resources, r)
	if r.UniqueID != 0 {
		f.resourcesByID[r.UniqueID] = r
	}
}

// AddAssignment registers a resource assignment.
func (f *File) AddAssignment(a *Assignment) {
	f.Assignments = append(f.Assignments, a)
}

// AddRelation registers a task dependency. It is linked into the tasks'
// Predecessors/Successors lists only when both ends resolve to a task that
// was actually read; a relation naming an unknown task is still recorded in
// Relations, but is left out of the per-task lists.
//
// That is what lets callers dereference both ends of any relation reached
// through Task.Predecessors or Task.Successors without a nil check.
func (f *File) AddRelation(r *Relation) {
	f.Relations = append(f.Relations, r)

	pred := f.TaskByID(r.PredecessorUniqueID)
	succ := f.TaskByID(r.SuccessorUniqueID)
	if pred == nil || succ == nil {
		return
	}
	pred.Successors = append(pred.Successors, r)
	succ.Predecessors = append(succ.Predecessors, r)
}

// CalendarByID looks up a calendar by its unique ID.
func (f *File) CalendarByID(id int) *Calendar { return f.calendarsByID[id] }

// TaskByID looks up a task by its unique ID.
func (f *File) TaskByID(id int) *Task { return f.tasksByID[id] }

// ResourceByID looks up a resource by its unique ID.
func (f *File) ResourceByID(id int) *Resource { return f.resourcesByID[id] }

// CalendarByName returns the first calendar with the given name. Names are
// not guaranteed unique, and derived resource calendars are often unnamed.
func (f *File) CalendarByName(name string) *Calendar {
	if name == "" {
		return nil
	}
	for _, c := range f.Calendars {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// TaskCalendar resolves a task's effective calendar: the task's own
// calendar if it has one, otherwise the project default. Mirrors MPXJ's
// Task.getEffectiveCalendar(), scoped down to the two sources this reader
// populates.
func (f *File) TaskCalendar(t *Task) *Calendar {
	if t.CalendarUniqueID != 0 {
		if c := f.CalendarByID(t.CalendarUniqueID); c != nil {
			return c
		}
	}
	return f.DefaultCalendar
}

// BaselineCalendar returns the calendar MS Project uses to interpret
// timephased baseline data: the calendar named by
// Properties.BaselineCalendarName if found, otherwise DefaultCalendar.
// Mirrors MPXJ's ProjectFile.getBaselineCalendar().
func (f *File) BaselineCalendar() *Calendar {
	if f.Properties != nil {
		if c := f.CalendarByName(f.Properties.BaselineCalendarName); c != nil {
			return c
		}
	}
	return f.DefaultCalendar
}

// TaskAssignments returns all resource assignments belonging to the task with
// the given unique ID, in file order.
func (f *File) TaskAssignments(taskUniqueID int) []*Assignment {
	var result []*Assignment
	for _, a := range f.Assignments {
		if a.TaskUniqueID == taskUniqueID {
			result = append(result, a)
		}
	}
	return result
}

// AssignmentCalendar resolves the effective calendar an assignment's scheduling
// is based on, mirroring MPXJ's ResourceAssignment.getEffectiveCalendar():
//   - If the task has an explicit calendar and the resource (when it is a work
//     resource and the task does not set IgnoreResourceCalendar) also has a
//     calendar, their working periods are intersected via IntersectCalendars.
//   - If only one of the two is set, that calendar is used.
//   - Otherwise the task's effective calendar (or DefaultCalendar) is used.
func (f *File) AssignmentCalendar(a *Assignment) *Calendar {
	t := f.TaskByID(a.TaskUniqueID)
	var explicitTaskCal *Calendar
	if t != nil && t.CalendarUniqueID != 0 {
		explicitTaskCal = f.CalendarByID(t.CalendarUniqueID)
	}
	var resCal *Calendar
	if r := f.ResourceByID(a.ResourceUniqueID); r != nil && r.Type == WorkResource {
		if t == nil || !t.IgnoreResourceCalendar {
			resCal = f.CalendarByID(r.CalendarUniqueID)
		}
	}
	if explicitTaskCal == nil {
		if resCal != nil {
			return resCal
		}
		if t != nil {
			return f.TaskCalendar(t)
		}
		return f.DefaultCalendar
	}
	if resCal == nil {
		return explicitTaskCal
	}
	return IntersectCalendars(explicitTaskCal, resCal)
}

// BaseCalendars returns the calendars that are not derived from another —
// the named calendars a user would pick from in MS Project.
func (f *File) BaseCalendars() []*Calendar {
	var result []*Calendar
	for _, c := range f.Calendars {
		if c.Parent == nil {
			result = append(result, c)
		}
	}
	return result
}
