package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"orbit/internal/hud"
)

func DesktopHandler(c *hud.Controller) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var patch hud.Patch
		if r.Method == http.MethodPost {
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
			dec.DisallowUnknownFields()
			if dec.Decode(&patch) != nil || dec.Decode(new(any)) != io.EOF {
				writeError(w, 400, "无效的桌面设置")
				return
			}
		}
		state, err := c.Update(r.Context(), patch)
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			writeError(w, 503, "桌面窗口正忙或尚未启动")
			return
		}
		if err != nil {
			writeError(w, 400, err.Error())
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, 200, state)
	}
}
