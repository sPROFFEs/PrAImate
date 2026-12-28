package main

import (
	"encoding/json"
	"time"

	"github.com/sPROFFEs/PrAImate/internal/core"
)

// Navigation state belongs to this unlocked desktop profile. Remote devices
// never receive the desktop's last conversation or write its startup view.
type WorkspaceView struct {
	Page string `json:"page"`
	Chat string `json:"chat"`
}

func (a *App) WorkspaceView() (WorkspaceView, error) {
	var view WorkspaceView
	c, err := a.requireCore()
	if err != nil {
		return view, err
	}
	data, err := c.GetSetting(a.ctx, core.ScopeGUI, "workspace.view")
	if err != nil || len(data) == 0 {
		return view, err
	}
	if err = json.Unmarshal(data, &view); err != nil {
		return WorkspaceView{}, err
	}
	if view.Chat != "" {
		if chat, e := c.GetChat(a.ctx, view.Chat); e != nil || chat.Settings.Archived {
			view.Chat = ""
		}
	}
	return view, nil
}
func (a *App) SaveWorkspaceView(page, id string) error {
	c, err := a.requireCore()
	if err != nil {
		return err
	}
	if page != "chats" {
		id = ""
	}
	data, err := json.Marshal(WorkspaceView{page, id})
	if err != nil {
		return err
	}
	return c.SetSetting(a.ctx, core.ScopeGUI, "workspace.view", data)
}

// Native windows do not subscribe to the server's event stream. Coalesce
// worker updates here as well, without forwarding prompts or output.
func (a *App) watchWorkerActivity() {
	manager := a.workers
	changes, stop := manager.SubscribeChanges()
	go func() {
		defer stop()
		pending := map[string]bool{}
		var flush <-chan time.Time
		for {
			select {
			case <-a.ctx.Done():
				return
			case id, ok := <-changes:
				if !ok {
					return
				}
				pending[id] = true
				if flush == nil {
					flush = time.After(350 * time.Millisecond)
				}
			case <-flush:
				flush = nil
				for id := range pending {
					p := manager.Progress(id)
					delete(p, "activity")
					a.emit(a.ctx, "praimate:worker-update", p)
					delete(pending, id)
				}
			}
		}
	}()
}

// Only emit after startup with an initialized event transport.
func (a *App) sessionsChanged() {
	if a.workers != nil && a.emit != nil {
		a.emitUIEvent("praimate:sessions-changed", true)
	}
}

type ActivitySummary struct {
	Counts  map[string]int `json:"counts"`
	Workers []string       `json:"workers"`
}

// Don't send model configuration, prompts or process details to the sidebar.
func (a *App) WorkspaceActivity() (ActivitySummary, error) {
	result := ActivitySummary{Counts: map[string]int{}}
	c, err := a.requireCore()
	if err != nil {
		return result, err
	}
	for _, id := range a.ActiveChatIDs() {
		chat, err := c.GetChat(a.ctx, id)
		if err != nil {
			continue
		}
		if chat.Settings.Surface == "studio" {
			result.Counts["documents"]++
		} else {
			result.Counts["chats"]++
		}
	}
	for _, term := range a.ListTerminalSessions() {
		if term.ChatID != "" {
			result.Counts["code"]++
		}
	}
	if a.workers != nil {
		runs, err := a.workers.List()
		if err == nil {
			for _, run := range runs {
				switch run.Status {
				case "running", "planning", "merging":
					result.Workers = append(result.Workers, run.ID)
				}
			}
		}
	}
	return result, nil
}
