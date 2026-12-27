package main

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"netscope/internal/journal"
	"netscope/internal/monitor"
)

// Keep drafts apart from the selected definition and from the add forms.
// Only one of task / preset is populated. A new dialog gets a new identity.
type definitionEditor struct {
	open, remove, saving         bool
	task                         journal.Task
	preset                       journal.TargetPreset
	name, origin, interval, slow string
	family, deadline             int
	problem                      string
}

func (a *workspace) canEditTask(t journal.Task) bool {
	l := &a.library
	return t.ID > 0 && a.page == 10 && l.store != nil && !a.closing && !l.reloading && !l.taskPending &&
		!a.storageBusy() && !l.scheduler.Enabled(t.ID) && l.scheduler.Active() != t.ID
}

func (a *workspace) editTask(t journal.Task, remove bool) {
	if !a.canEditTask(t) || a.dialogOpen() {
		return
	}
	a.editor = &definitionEditor{open: true, remove: remove, task: t, name: t.Name, interval: strconv.Itoa(t.IntervalSec), slow: strconv.Itoa(t.SlowMS)}
}

func (a *workspace) editPreset(p journal.TargetPreset, remove bool) {
	if p.ID <= 0 || a.page != analysisPage || a.library.store == nil || a.anyBusy() || a.closing || a.dialogOpen() || a.analysis.loading {
		return
	}
	a.editor = &definitionEditor{open: true, remove: remove, preset: p, name: p.Name, origin: p.Origin, family: p.Family, deadline: p.Deadline}
}

func (a *workspace) saveDefinition() {
	e := a.editor
	if e == nil || !e.open || e.saving || a.closing || a.library.store == nil {
		return
	}
	if e.task.ID != 0 {
		if a.canEditTask(e.task) {
			a.submitTaskEdit(e)
		}
		return
	}
	if e.preset.ID > 0 && a.page == analysisPage && !a.anyBusy() {
		a.submitPresetEdit(e)
	}
}

func (a *workspace) submitTaskEdit(e *definitionEditor) {
	l := &a.library
	old, remove := e.task, e.remove
	next := old
	if !remove {
		next.Name = strings.TrimSpace(e.name)
		next.IntervalSec, _ = strconv.Atoi(strings.TrimSpace(e.interval))
		next.SlowMS, _ = strconv.Atoi(strings.TrimSpace(e.slow))
		if _, err := monitor.Validate(next); err != nil {
			e.problem = err.Error()
			return
		}
	}
	e.saving, l.taskPending = true, true
	job := journalJob{kind: "change paused monitor", write: true, run: func(ctx context.Context, s *journal.Store) (any, error) {
		if remove {
			return nil, s.DeleteTask(ctx, old)
		}
		return nil, s.UpdateTask(ctx, old, next)
	}}
	job.apply = func(_ any, err error) {
		e.saving, l.taskPending = false, false
		if err != nil {
			if errors.Is(err, journal.ErrDefinitionChanged) {
				// No task should continue running from an outdated definition.
				l.scheduler.PauseAll()
				l.reloadTasks()
			}
			a.finishDefinition(e, err, "")
			return
		}
		msg := "Monitor updated and paused"
		for i, t := range l.tasks {
			if t.ID != old.ID {
				continue
			}
			if remove {
				l.tasks = append(l.tasks[:i], l.tasks[i+1:]...)
				msg = "Monitor removed; existing observations retained"
				delete(l.latest, old.ID)
				l.ensureTaskSelection()
			} else {
				l.tasks[i] = next
				l.revealMonitor(next.ID)
				if l.filterTask == next.ID {
					l.filterTaskName = next.Name
				}
			}
			break
		}
		a.finishDefinition(e, nil, msg)
	}
	if err := l.db.submitOrError(job); err != nil {
		job.apply(nil, err)
	}
}

func (l *libraryState) ensureTaskSelection() {
	for _, t := range l.tasks {
		if t.ID == l.selectedTask {
			return
		}
	}
	l.selectedTask = 0
	if len(l.tasks) > 0 {
		l.selectedTask = l.tasks[0].ID
	}
	l.series = nil
	l.trendIndex = 0
	l.trendWindow.reset()
}

func (l *libraryState) reloadTasks() {
	l.taskPending = true
	job := journalJob{kind: "reload changed monitors", run: func(ctx context.Context, s *journal.Store) (any, error) { return s.Tasks(ctx) }}
	job.apply = func(v any, err error) {
		l.taskPending = false
		l.tasks = nil
		if err != nil {
			l.fail(err)
		} else {
			l.tasks = v.([]journal.Task)
			for _, task := range l.tasks {
				if l.filterTask == task.ID {
					l.filterTaskName = task.Name
				}
			}
		}
		l.ensureTaskSelection()
		l.dirty = true
	}
	if err := l.db.submitOrError(job); err != nil {
		job.apply(nil, err)
	}
}

func (a *workspace) submitPresetEdit(e *definitionEditor) {
	old, remove := e.preset, e.remove
	next := journal.TargetPreset{ID: old.ID, Name: e.name, Origin: e.origin, Family: e.family, Deadline: e.deadline}
	e.saving = true
	job := journalJob{kind: "change target preset", write: true, run: func(ctx context.Context, s *journal.Store) (any, error) {
		if remove {
			return nil, s.DeletePreset(ctx, old)
		}
		return nil, s.UpdatePreset(ctx, old, next)
	}}
	job.apply = func(_ any, err error) {
		e.saving = false
		msg := "Target updated"
		if remove {
			msg = "Target removed"
		}
		if err == nil || errors.Is(err, journal.ErrDefinitionChanged) {
			a.analysis.presetQuery = ""
			a.refreshAnalysis()
		}
		a.finishDefinition(e, err, msg)
	}
	if err := a.library.db.submitOrError(job); err != nil {
		job.apply(nil, err)
	}
}

func (a *workspace) finishDefinition(e *definitionEditor, err error, notice string) {
	if err != nil {
		notice = err.Error()
		if a.editor == e && !errors.Is(err, journal.ErrDefinitionChanged) {
			e.problem = notice
			return
		}
	}
	if a.editor == e {
		a.editor = nil
	}
	if e.task.ID != 0 {
		a.library.monitorNotice = notice
	} else {
		a.analysis.presetNotice = notice
	}
}
