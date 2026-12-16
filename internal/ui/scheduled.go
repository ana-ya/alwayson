package ui

import (
	"net/http"

	"github.com/triageagent-dev/alwayson/internal/browsersession"
)

func (o Options) scheduledTasks(w http.ResponseWriter, r *http.Request) {
	if browsersession.FromContext(r.Context()) == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "browser session required"})
		return
	}
	tasks := o.Scheduler.List(r.Context())
	for i := range tasks {
		tasks[i].Report = ""
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": tasks})
}

func (o Options) scheduledTask(w http.ResponseWriter, r *http.Request) {
	if browsersession.FromContext(r.Context()) == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "browser session required"})
		return
	}
	task, err := o.Scheduler.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "task not found"})
		return
	}
	writeJSON(w, http.StatusOK, task)
}
