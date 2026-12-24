package engine

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"

	"beeruva/internal/ai"
	"beeruva/internal/classify"
	"beeruva/internal/sys"
)

// Run is the background loop. It sleeps until a watched folder changes, a scan is asked for, or half an hour passes.
func (e *Engine) Run() {
	go e.watch()
	tick := time.NewTicker(30 * time.Minute)
	defer tick.Stop()
	aiTick := time.NewTicker(3 * time.Minute)
	defer aiTick.Stop()
	e.Scan(false)
	for {
		select {
		case <-e.stop:
			return
		case asked := <-e.wake:
			e.runScan(asked)
			if asked {
				e.nameWithAI()
			}
		case <-tick.C:
			e.runScan(false)
		case <-aiTick.C:
			// Naming in the background waits until the laptop is idle and plugged in.
			if !sys.OnBattery() && sys.IdleSeconds() > 120 {
				e.nameWithAI()
			}
		}
	}
}

func (e *Engine) watch() {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return
	}
	defer w.Close()
	set := func() {
		for _, p := range w.WatchList() {
			w.Remove(p)
		}
		for _, f := range e.Folders() {
			w.Add(f.Path)
		}
	}
	set()
	settle := time.NewTimer(time.Hour)
	settle.Stop()
	for {
		select {
		case <-e.stop:
			return
		case <-e.rewatch:
			set()
		case ev, ok := <-w.Events:
			if !ok {
				return
			}
			if ev.Op == fsnotify.Chmod || halfDone[extOf(ev.Name)] || strings.HasPrefix(filepath.Base(ev.Name), "~$") {
				continue
			}
			settle.Reset(6 * time.Second) // wait for downloads and copies to finish
		case <-settle.C:
			e.Scan(false)
		case _, ok := <-w.Errors:
			if !ok {
				return
			}
		}
	}
}

// NameNow runs the local AI at once, even on battery.
func (e *Engine) NameNow() { e.aiNow.Store(true); e.Scan(true) }

// nameWithAI asks the local model for a better name where the rules had little to go on.
func (e *Engine) nameWithAI() {
	model := e.Get("ai", "")
	if model == "" || e.stopped() {
		return
	}
	forced := e.aiNow.Swap(false)
	list := e.rows(`loose=1 AND aist=0 AND kind='doc' AND length(head)>=40 AND id IN (SELECT file FROM plans WHERE kind='sort' AND skipped=0 AND edited=0)`)
	all := e.Get("rename", "unclear")
	if all == "never" {
		return
	}
	var todo []row
	for _, f := range list {
		s := stem(f.name)
		r := classify.Document(s, f.head, nil, all)
		if classify.NeedsTitle(r.Type) && (all == "all" || classify.Unclear(s)) {
			todo = append(todo, f)
		}
	}
	if len(todo) == 0 {
		return
	}
	setErr := func(s string) { e.prog.Lock(); e.prog.AIError = s; e.prog.Unlock() }
	var pick *ai.Choice
	for _, m := range e.AI.Models() {
		if m.ID == model {
			m := m
			pick = &m
		}
	}
	if pick == nil {
		setErr("The chosen AI model was not found. Pick another one in Settings.")
		return
	}
	if free := sys.FreeRAMMB(); free > 0 && free < ai.NeedMB(pick.MB) && !forced {
		setErr("Not enough free memory for the AI right now. Built-in rules were used instead.")
		return
	}
	setErr("")
	e.busy.Store(true)
	defer e.busy.Store(false)
	bad := 0
	for i, f := range todo {
		if e.stopped() || bad >= 3 {
			break
		}
		if len(e.wake) > 0 { // something newer needs attention first
			break
		}
		e.prog.set("Naming with local AI", i, len(todo))
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			select {
			case <-e.stop:
				cancel()
			case <-ctx.Done():
			}
		}()
		a, err := e.AI.Name(ctx, model, f.name, f.head)
		cancel()
		if err != nil {
			bad++
			setErr("The local AI had a problem: " + err.Error())
			continue
		}
		title := classify.SafeName(classify.HideNumbers(a))
		if !ai.Grounded(title, f.head) || classify.Unclear(title) {
			title = ""
		}
		e.exec(`UPDATE files SET aist=1,aititle=? WHERE id=?`, title, f.id)
	}
	e.AI.Unload(model)
	e.suggest()
	e.prog.set("", 0, 0)
}

// Status is the state shown at the top of the screen.
type Status struct {
	Busy    bool   `json:"busy"`
	Phase   string `json:"phase"`
	Done    int    `json:"done"`
	Total   int    `json:"total"`
	Last    int64  `json:"last"`
	Files   int    `json:"files"`
	Sort    int    `json:"sort"`
	Ready   int    `json:"ready"`
	Check   int    `json:"check"`
	Copies  int    `json:"copies"`
	Kept    int    `json:"kept"`
	Library string `json:"library"`
	AIError string `json:"aiError"`
	Folders int    `json:"folders"`
}

// Status returns counts and progress.
func (e *Engine) Status() Status {
	s := Status{Busy: e.busy.Load(), Library: e.Library()}
	e.prog.Lock()
	s.Phase, s.Done, s.Total, s.Last, s.AIError = e.prog.Phase, e.prog.Done, e.prog.Total, e.prog.Last, e.prog.AIError
	e.prog.Unlock()
	e.DB.QueryRow(`SELECT COUNT(*) FROM files`).Scan(&s.Files)
	e.DB.QueryRow(`SELECT COALESCE(SUM(kind='sort'),0),COALESCE(SUM(kind<>'sort'),0) FROM plans WHERE skipped=0`).Scan(&s.Sort, &s.Copies)
	e.DB.QueryRow(`SELECT COALESCE(SUM(skipped=0 AND kind='sort' AND (score>=70 OR edited=1)),0),COALESCE(SUM(skipped=1),0) FROM plans`).Scan(&s.Ready, &s.Kept)
	s.Check = s.Sort - s.Ready
	e.DB.QueryRow(`SELECT COUNT(*) FROM folders`).Scan(&s.Folders)
	return s
}

// Suggestion is one row on the Tidy screen.
type Suggestion struct {
	ID     int64  `json:"id"`
	Old    string `json:"old"`
	In     string `json:"in"`
	Kind   string `json:"kind"`
	Folder string `json:"folder"`
	Name   string `json:"name"`
	Why    string `json:"why"`
	Score  int    `json:"score"`
	Source string `json:"source"`
	Size   int64  `json:"size"`
	Edited bool   `json:"edited"`
	Type   string `json:"type"`
}

// Suggestions lists everything waiting for a decision.
func (e *Engine) Suggestions(skipped bool) []Suggestion {
	out := []Suggestion{}
	r, err := e.DB.Query(`SELECT f.id,f.name,f.dir,p.kind,p.folder,p.name,p.why,p.score,p.source,f.size,p.edited,f.kind FROM plans p JOIN files f ON f.id=p.file WHERE p.skipped=? ORDER BY p.folder,p.score DESC,f.name`, skipped)
	if err != nil {
		return out
	}
	defer r.Close()
	for r.Next() {
		var s Suggestion
		if r.Scan(&s.ID, &s.Old, &s.In, &s.Kind, &s.Folder, &s.Name, &s.Why, &s.Score, &s.Source, &s.Size, &s.Edited, &s.Type) == nil {
			out = append(out, s)
		}
	}
	return out
}

// Edit changes the suggested name or folder. The file's type (its ending) always stays the same.
func (e *Engine) Edit(id int64, folder, name string) (Suggestion, error) {
	var s Suggestion
	var ext string
	if e.DB.QueryRow(`SELECT f.ext FROM plans p JOIN files f ON f.id=p.file WHERE f.id=?`, id).Scan(&ext) != nil {
		return s, userErr("That file is no longer on the list.")
	}
	folder = classify.SafeFolder(folder)
	if ext != "" && strings.EqualFold(extOf(name), ext) {
		name = stem(name)
	}
	name = classify.SafeName(name)
	if name == "" || folder == "" {
		return s, userErr("A file needs both a name and a folder.")
	}
	if ext != "" {
		name += "." + ext
	}
	s.ID, s.Folder, s.Name = id, folder, name
	return s, e.exec(`UPDATE plans SET folder=?,name=?,edited=1,score=100 WHERE file=?`, folder, name, id)
}

// Skip hides suggestions, or brings them back.
func (e *Engine) Skip(ids []int64, skip bool) {
	for _, id := range ids {
		e.exec(`UPDATE plans SET skipped=? WHERE file=?`, skip, id)
	}
}
