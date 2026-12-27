package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"orbit/internal/config"
	"orbit/internal/instance"
	"orbit/internal/model"
	"orbit/internal/update"
)

func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	prerelease := r.URL.Query().Get("prerelease") == "1" || strings.EqualFold(r.URL.Query().Get("prerelease"), "true")
	client := s.updateClient()
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	res, err := client.Check(ctx, s.Version, prerelease)
	if err != nil {
		writeError(w, http.StatusBadGateway, "无法检查更新: "+err.Error())
		return
	}
	act := s.updateActivity()
	writeJSON(w, http.StatusOK, map[string]any{
		"current":         res.Current,
		"latest":          res.Latest,
		"tag":             res.Tag,
		"name":            res.Name,
		"htmlUrl":         res.HTMLURL,
		"prerelease":      res.Prerelease,
		"updateAvailable": res.UpdateAvailable,
		"activity":        act,
		"blocked":         act.Blocked(),
		"reasons":         act.Reasons(),
	})
}

func (s *Server) handleUpdateApply(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Force      bool  `json:"force"`
		Prerelease bool  `json:"prerelease"`
		Restart    *bool `json:"restart"`
	}
	if r.Body != nil {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
		if err := dec.Decode(&body); (err != nil && err != io.EOF) || dec.Decode(new(any)) != io.EOF {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
			return
		}
	}
	restart := true
	if body.Restart != nil {
		restart = *body.Restart
	}
	act := s.updateActivity()
	if err := update.CheckSafe(act, body.Force); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if strings.TrimSpace(s.Exe) == "" {
		writeError(w, http.StatusInternalServerError, "无法确定 orbit.exe 路径")
		return
	}
	if os.Getenv("ORBIT_LAUNCHER") == "magpie" {
		writeError(w, http.StatusConflict, "请在 Magpie 中更新插件")
		return
	}
	lock, err := instance.AcquireUpdate(s.Exe)
	if err != nil {
		writeError(w, http.StatusConflict, "无法获取更新锁，请稍后再试")
		return
	}
	defer lock.Release()
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	prepared, err := update.Prepare(ctx, update.PrepareOptions{
		Current:    s.Version,
		ExePath:    s.Exe,
		Force:      body.Force,
		Prerelease: body.Prerelease,
		Activity:   act,
		Client:     s.updateClient(),
	})
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	if prepared.Check == nil || !prepared.Check.UpdateAvailable {
		update.CleanupPrepared(prepared)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":              true,
			"updateAvailable": false,
			"current":         s.Version,
		})
		return
	}
	if err := update.CheckSafe(s.updateActivity(), body.Force); err != nil {
		update.CleanupPrepared(prepared)
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err := update.StartHelper(s.Exe, prepared.Staged, os.Getpid(), restart, s.RestartArgs); err != nil {
		update.CleanupPrepared(prepared)
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = os.Remove(prepared.SumsPath)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"updateAvailable": true,
		"latest":          prepared.Check.Latest,
		"restarting":      restart,
	})
	if s.Shutdown != nil {
		go s.Shutdown()
	}
}

func (s *Server) updateClient() *update.Client {
	if s.UpdateClient != nil {
		return s.UpdateClient
	}
	return &update.Client{UserAgent: "orbit/" + s.Version}
}

func (s *Server) updateActivity() update.Activity {
	var act update.Activity
	if s.Store != nil {
		snap := s.Store.Snapshot(nil, model.ACPStatus{})
		act.PendingApprovals = len(snap.Approvals)
		for _, m := range snap.Messages {
			if m.Status == "queued" || m.Status == "delivering" {
				act.InFlightDeliveries++
			}
		}
		// Snapshot caps messages at 100; persisted state.json has the full list.
		if disk := update.InspectDisk(config.StateFile(), ""); disk.InFlightDeliveries > act.InFlightDeliveries {
			act.InFlightDeliveries = disk.InFlightDeliveries
		}
	}
	if s.tasks != nil {
		for _, task := range s.tasks.List() {
			if task.State == taskStateQueued || task.State == taskStateRunning {
				act.ActiveTasks++
			}
		}
	}
	return act
}
