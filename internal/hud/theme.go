package hud

import "orbit/internal/model"

// Appearance choices for the floating HUD. They mirror the web panel themes
// so both surfaces can share the same vocabulary.
const (
	ThemeSystem = "system"
	ThemeDark   = "dark"
	ThemeLight  = "light"
	ThemeWarm   = "warm"

	// DefaultTheme follows the Windows light/dark setting.
	DefaultTheme = ThemeSystem
)

type themeOption struct {
	Key   string
	Label string
}

var themeOptionList = []themeOption{
	{ThemeSystem, "跟随系统"},
	{ThemeDark, "暗夜"},
	{ThemeLight, "日光"},
	{ThemeWarm, "暖纸"},
}

func themeChoices() []themeOption { return themeOptionList }

func themeLabel(key string) string {
	for _, opt := range themeOptionList {
		if opt.Key == key {
			return opt.Label
		}
	}
	return "暗夜"
}

// nextThemeChoice cycles the appearance choice used by the capsule quick
// actions: follow system -> dark -> light -> warm -> follow system.
func nextThemeChoice(cur string) string {
	switch normalizeTheme(cur) {
	case ThemeSystem:
		return ThemeDark
	case ThemeDark:
		return ThemeLight
	case ThemeLight:
		return ThemeWarm
	default:
		return ThemeSystem
	}
}

func normalizeTheme(s string) string {
	switch s {
	case ThemeSystem, ThemeDark, ThemeLight, ThemeWarm:
		return s
	default:
		return DefaultTheme
	}
}

// resolveTheme turns a stored choice into a concrete palette key. "system"
// resolves to dark or light only; warm is always an explicit choice.
func resolveTheme(choice string, systemLight bool) string {
	switch normalizeTheme(choice) {
	case ThemeLight:
		return ThemeLight
	case ThemeWarm:
		return ThemeWarm
	case ThemeSystem:
		if systemLight {
			return ThemeLight
		}
		return ThemeDark
	default:
		return ThemeDark
	}
}

// hudPalette holds every theme-dependent color used by the HUD renderer.
// Status/accent hues (amber/green/red/cyan and agent brand colors) stay
// semantic; surfaces, text and control backgrounds come from here.
type hudPalette struct {
	capsuleBody       []gradStop
	capsuleSheenAlpha float64
	capsuleGlowScale  float64
	capsuleShadow     float64
	sweepAlpha        float64

	panelBody       []gradStop
	panelShadow     float64
	panelSheenAlpha float64
	panelGlowScale  float64
	cardBody        []gradStop

	text  color
	muted color
	dim   color
	ink   color

	divider       color
	dividerAlpha  float64
	rowHover      color
	rowHoverAlpha float64

	amberText color
	cyanText  color
	greenText color
	redText   color

	denyBG      []gradStop
	denyHoverBG []gradStop
	denyText    color

	pillBG    color
	pillAlpha float64
	pillText  color

	logoStops    []gradStop
	logoGlow     color
	logoGlowSize float64
}

var (
	darkPalette = hudPalette{
		capsuleBody: []gradStop{
			{0, rgb(22, 29, 56), 0.97},
			{0.55, rgb(13, 18, 38), 0.97},
			{1, rgb(8, 12, 26), 0.97},
		},
		capsuleSheenAlpha: 0.11,
		capsuleGlowScale:  1,
		capsuleShadow:     0.34,
		sweepAlpha:        0.13,
		panelBody: []gradStop{
			{0, rgb(18, 25, 50), 0.96},
			{0.55, rgb(12, 18, 36), 0.965},
			{1, rgb(8, 12, 25), 0.97},
		},
		panelShadow:     0.42,
		panelSheenAlpha: 0.07,
		panelGlowScale:  1,
		cardBody: []gradStop{
			{0, rgb(30, 34, 62), 0.88},
			{1, rgb(16, 21, 43), 0.88},
		},
		text:          rgb(236, 242, 255),
		muted:         rgb(168, 182, 214),
		dim:           rgb(147, 161, 192),
		ink:           rgb(11, 16, 32),
		divider:       rgb(255, 255, 255),
		dividerAlpha:  0.08,
		rowHover:      rgb(255, 255, 255),
		rowHoverAlpha: 0.085,
		amberText:     colAmber,
		cyanText:      colCyan,
		greenText:     colGreen,
		redText:       rgb(248, 113, 113),
		denyBG: []gradStop{
			{0, rgb(46, 26, 38), 0.92},
			{1, rgb(30, 18, 30), 0.92},
		},
		denyHoverBG: []gradStop{
			{0, rgb(72, 32, 48), 0.96},
			{1, rgb(50, 24, 38), 0.96},
		},
		denyText:  rgb(255, 190, 190),
		pillBG:    rgb(66, 45, 12),
		pillAlpha: 0.72,
		pillText:  colAmber,
		logoStops: []gradStop{
			{0, rgb(34, 211, 238), 1},
			{0.38, rgb(59, 130, 246), 1},
			{0.68, rgb(139, 92, 246), 1},
			{1, rgb(236, 72, 153), 1},
		},
		logoGlow:     colViolet,
		logoGlowSize: 0.28,
	}

	lightPalette = hudPalette{
		capsuleBody: []gradStop{
			{0, rgb(255, 255, 255), 0.975},
			{0.55, rgb(244, 247, 255), 0.975},
			{1, rgb(230, 237, 252), 0.985},
		},
		capsuleSheenAlpha: 0.55,
		capsuleGlowScale:  0.72,
		capsuleShadow:     0.18,
		sweepAlpha:        0.60,
		panelBody: []gradStop{
			{0, rgb(255, 255, 255), 0.975},
			{0.55, rgb(246, 248, 255), 0.98},
			{1, rgb(236, 241, 253), 0.985},
		},
		panelShadow:     0.20,
		panelSheenAlpha: 0.40,
		panelGlowScale:  0.72,
		cardBody: []gradStop{
			{0, rgb(255, 255, 255), 0.95},
			{1, rgb(239, 244, 253), 0.95},
		},
		text:          rgb(29, 38, 66),
		muted:         rgb(70, 84, 111),
		dim:           rgb(75, 88, 115),
		ink:           rgb(15, 23, 42),
		divider:       rgb(29, 38, 66),
		dividerAlpha:  0.10,
		rowHover:      rgb(29, 38, 66),
		rowHoverAlpha: 0.055,
		amberText:     rgb(150, 68, 10),
		cyanText:      rgb(11, 102, 128),
		greenText:     rgb(17, 107, 51),
		redText:       rgb(184, 28, 28),
		denyBG: []gradStop{
			{0, rgb(254, 226, 226), 0.92},
			{1, rgb(254, 215, 215), 0.92},
		},
		denyHoverBG: []gradStop{
			{0, rgb(254, 202, 202), 0.96},
			{1, rgb(252, 165, 165), 0.96},
		},
		denyText:  rgb(127, 29, 29),
		pillBG:    rgb(254, 243, 199),
		pillAlpha: 0.88,
		pillText:  rgb(146, 64, 14),
		logoStops: []gradStop{
			{0, rgb(8, 145, 178), 1},
			{0.38, rgb(37, 99, 235), 1},
			{0.68, rgb(124, 58, 237), 1},
			{1, rgb(219, 39, 119), 1},
		},
		logoGlow:     rgb(37, 99, 235),
		logoGlowSize: 0.10,
	}

	warmPalette = hudPalette{
		capsuleBody: []gradStop{
			{0, rgb(255, 250, 240), 0.975},
			{0.55, rgb(247, 238, 222), 0.975},
			{1, rgb(236, 224, 203), 0.985},
		},
		capsuleSheenAlpha: 0.45,
		capsuleGlowScale:  0.82,
		capsuleShadow:     0.22,
		sweepAlpha:        0.52,
		panelBody: []gradStop{
			{0, rgb(255, 251, 243), 0.975},
			{0.55, rgb(249, 241, 227), 0.98},
			{1, rgb(241, 230, 211), 0.985},
		},
		panelShadow:     0.22,
		panelSheenAlpha: 0.35,
		panelGlowScale:  0.82,
		cardBody: []gradStop{
			{0, rgb(255, 252, 246), 0.95},
			{1, rgb(244, 235, 219), 0.95},
		},
		text:          rgb(45, 35, 24),
		muted:         rgb(87, 74, 57),
		dim:           rgb(91, 78, 60),
		ink:           rgb(34, 26, 17),
		divider:       rgb(45, 35, 24),
		dividerAlpha:  0.11,
		rowHover:      rgb(45, 35, 24),
		rowHoverAlpha: 0.06,
		amberText:     rgb(143, 63, 7),
		cyanText:      rgb(9, 92, 115),
		greenText:     rgb(15, 95, 45),
		redText:       rgb(173, 28, 28),
		denyBG: []gradStop{
			{0, rgb(251, 231, 222), 0.92},
			{1, rgb(245, 220, 209), 0.92},
		},
		denyHoverBG: []gradStop{
			{0, rgb(247, 214, 202), 0.96},
			{1, rgb(242, 201, 187), 0.96},
		},
		denyText:  rgb(153, 42, 30),
		pillBG:    rgb(249, 231, 190),
		pillAlpha: 0.90,
		pillText:  rgb(124, 64, 20),
		logoStops: []gradStop{
			{0, rgb(15, 118, 110), 1},
			{0.38, rgb(180, 83, 9), 1},
			{0.68, rgb(154, 91, 47), 1},
			{1, rgb(176, 80, 106), 1},
		},
		logoGlow:     rgb(180, 83, 9),
		logoGlowSize: 0.12,
	}
)

// allowButtonStops is the green fill behind the white "允许" label. The stops
// are dark enough for white text to keep at least 4.5:1 contrast.
var allowButtonStops = []gradStop{
	{0, rgb(22, 128, 60), 1},
	{0.5, rgb(20, 108, 54), 1},
	{1, rgb(22, 101, 52), 1},
}

func paletteFor(key string) *hudPalette {
	switch key {
	case ThemeLight:
		return &lightPalette
	case ThemeWarm:
		return &warmPalette
	default:
		return &darkPalette
	}
}

func (p *hudPalette) statusColor(s model.Status) color {
	switch s {
	case model.StatusWaitingApproval:
		return p.amberText
	case model.StatusWorking:
		return p.cyanText
	case model.StatusDone:
		return p.greenText
	case model.StatusError:
		return p.redText
	default:
		return p.muted
	}
}
