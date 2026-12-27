//go:build windows

package hud

func (l *hudLayout) addGlanceHits() {
	p, q := l.panel, l.quick
	l.hits = append(l.hits, hitArea{kind: "glance", id: "switch", x: p.x + panelPad, y: p.y + l.spec.footerRel, w: p.w - 2*panelPad, h: 20})
	l.quickHits = append(l.quickHits, hitArea{kind: "glance", id: "switch", x: q.x + quickPad, y: q.y + q.h - quickPad - quickFooterH, w: q.w - 2*quickPad, h: quickFooterH})
}

func drawGlance(c *canvas, te *textEngine, sc *scene, th *hudPalette, x, y, w int) {
	g := sc.glance
	text, col := g.Primary, th.text
	if sc.showQuota && g.Detail != "" {
		text = g.Detail
	}
	link := ""
	if g.Detail != "" {
		link = "额度 ›"
		if sc.showQuota {
			link = "今日 ›"
		}
		if sc.hoverKey == "glance:switch" || sc.pressKey == "glance:switch" {
			c.fillRoundRect(float64(x-4), float64(y-10), float64(w+8), 20, 8, th.accentSoft, 1)
		}
	}
	accent := th.accentDeep
	switch g.Level {
	case 1:
		accent = th.amberText
	case 2:
		accent = th.redText
	}
	if link != "" {
		if !sc.showQuota && g.Level > 0 {
			link = "! " + link
		}
		lw := te.measure(link, 12, 600)
		te.drawLine(c, link, x+w-lw, y, 12, 600, accent, 1, lw+1)
		w -= lw + 8
	}
	if g.Level > 0 && (sc.showQuota || g.Detail == "") {
		col = accent
	}
	px := 13
	if te.measure(text, px, 400) > w {
		px = 12
	}
	te.drawLine(c, text, x, y, px, 400, col, 1, w)
}
