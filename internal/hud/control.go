package hud

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
)

// Values are optional so independent clients can update one setting without
// overwriting a simultaneous drag, theme change or tray action.
type Patch struct {
	Vertical       *bool         `json:"vertical"`
	Hotkeys        *hotkeyConfig `json:"hotkeys"`
	IdleActions    *IdleActions  `json:"idleActions"`
	Placement      *string       `json:"placement"`
	Mode           *string       `json:"mode"`
	Opacity        *int          `json:"opacity"`
	Outline        *int          `json:"outline"`
	Icons          *int          `json:"icons"`
	Text           *int          `json:"text"`
	Still          *bool         `json:"still"`
	Backdrop       *bool         `json:"backdrop"`
	QuietIdle      *bool         `json:"quietIdle"`
	FirstAgent     *string       `json:"firstAgent"`
	AgentOrder     *string       `json:"agentOrder"`
	HiddenAgents   *string       `json:"hiddenAgents"`
	HideFullscreen *bool         `json:"hideFullscreen"`
	Through        *bool         `json:"through"`
	Hidden         *bool         `json:"hidden"`
	Monitor        *string       `json:"monitor"`
	Edge           *string       `json:"edge"`
	Scale          *float64      `json:"scale"`
	Theme          *string       `json:"theme"`
	Offset         *float64      `json:"offset"`
}

func assign[T any](dst *T, src *T) {
	if src != nil {
		*dst = *src
	}
}
func (p Patch) apply(d Dock) (Dock, error) {
	assign(&d.Mode, p.Mode)
	assign(&d.Vertical, p.Vertical)
	assign(&d.IdleActions, p.IdleActions)
	if p.Placement != nil && !slices.Contains(placements[:], *p.Placement) {
		return Dock{}, errors.New("未知的悬浮位置")
	}
	assign(&d.Placement, p.Placement)
	if p.Mode != nil && d.Mode == "edge" {
		d.Placement = ""
	} else if d.Mode == "edge" && d.Placement != "" {
		d.Mode = "mini"
	}
	assign(&d.Opacity, p.Opacity)
	assign(&d.Outline, p.Outline)
	assign(&d.Icons, p.Icons)
	assign(&d.Text, p.Text)
	assign(&d.Still, p.Still)
	assign(&d.Backdrop, p.Backdrop)
	assign(&d.QuietIdle, p.QuietIdle)
	assign(&d.FirstAgent, p.FirstAgent)
	// Unlike loading an old file, reject malformed edits atomically.
	for _, field := range []*string{p.AgentOrder, p.HiddenAgents} {
		if field == nil || *field == "" {
			continue
		}
		ids := strings.Split(*field, ",")
		if len(ids) > len(catalogOrder) {
			return Dock{}, errors.New("角色数量不正确")
		}
		for i, id := range ids {
			if !slices.Contains(catalogOrder, id) || slices.Contains(ids[:i], id) {
				return Dock{}, errors.New("未知或重复的角色")
			}
		}
	}
	if p.AgentOrder != nil {
		ids := strings.Split(*p.AgentOrder, ",")
		legacy := len(ids) == len(AgentOrder) && !slices.ContainsFunc(ids, func(id string) bool { return !slices.Contains(AgentOrder, id) })
		if *p.AgentOrder != "" && !legacy && len(ids) != len(catalogOrder) {
			return Dock{}, errors.New("请提供完整的角色顺序")
		}
		d.AgentOrder = orderSetting(ids)
	}
	if p.HiddenAgents != nil {
		d.HiddenAgents = hiddenSetting(strings.Split(*p.HiddenAgents, ","))
	}
	assign(&d.HideFullscreen, p.HideFullscreen)
	assign(&d.Through, p.Through)
	assign(&d.Hidden, p.Hidden)
	assign(&d.Monitor, p.Monitor)
	assign(&d.Edge, p.Edge)
	assign(&d.Scale, p.Scale)
	assign(&d.Offset, p.Offset)
	assign(&d.Theme, p.Theme)
	if d != normalizeDock(d) {
		return Dock{}, errors.New("外观参数超出范围")
	}
	return d, nil
}

type Screen struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type hotkeyConfig struct {
	Toggle    string `json:"toggle"`
	Workbench string `json:"workbench"`
	Quick     string `json:"quick"`
}

type Desktop struct {
	Gestures map[string][2]string `json:"gestures"`
	Hotkeys  hotkeyConfig         `json:"hotkeys"`
	Dock     Dock                 `json:"dock"`
	Screens  []Screen             `json:"screens"`
	Active   string               `json:"active"`
}
type command struct {
	restore  bool
	ctx      context.Context
	patch    Patch
	response chan result
}
type result struct {
	desktop Desktop
	err     error
}
type Controller struct{ requests chan command }

func NewController() *Controller { return &Controller{requests: make(chan command)} }
func (c *Controller) Update(ctx context.Context, p Patch) (Desktop, error) {
	return c.update(ctx, p, false)
}
func (c *Controller) update(ctx context.Context, p Patch, restore bool) (Desktop, error) {
	ctx, cancel := context.WithTimeout(ctx, 1400*time.Millisecond)
	defer cancel()
	req := command{restore, ctx, p, make(chan result, 1)}
	select {
	case c.requests <- req:
	case <-ctx.Done():
		return Desktop{}, ctx.Err()
	}
	select {
	case r := <-req.response:
		return r.desktop, r.err
	case <-ctx.Done():
		return Desktop{}, ctx.Err()
	}
}
func (c *Controller) Restore() {
	off := false
	_, _ = c.update(context.Background(), Patch{Through: &off, Hidden: &off}, true)
}
