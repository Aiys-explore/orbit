package server

import (
	"encoding/json"
	"errors"
	"net/http"

	"orbit/internal/autostart"
)

func (s *Server) handleGetAutostart(w http.ResponseWriter, r *http.Request) {
	st, err := autostart.GetFor(s.Exe)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleSetAutostart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil || body.Enabled == nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	var err error
	if *body.Enabled {
		err = autostart.Enable(s.Exe)
	} else {
		err = autostart.DisableFor(s.Exe)
	}
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, autostart.ErrUnsupported) {
			status = http.StatusBadRequest
		} else if errors.Is(err, autostart.ErrShortcut) || errors.Is(err, autostart.ErrOtherRegistration) {
			status = http.StatusConflict
		}
		writeError(w, status, err.Error())
		return
	}
	st, getErr := autostart.GetFor(s.Exe)
	if getErr != nil {
		writeError(w, http.StatusInternalServerError, getErr.Error())
		return
	}
	writeJSON(w, http.StatusOK, st)
}
