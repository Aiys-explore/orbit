package hud

import (
	"orbit/internal/brand"
	"orbit/internal/model"
)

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

// flat keeps the two-stop surface shape while painting one solid colour, so
// every surface reads as flat manga colour with no gradient or sheen.
func flat(c color, a float64) []gradStop {
	return []gradStop{{0, c, a}, {1, c, a}}
}

// hudPalette holds every theme-dependent color used by the HUD renderer.
// The HUD shares the web panel's rounded manga vocabulary: blue paper
// surfaces, deep-blue ink outlines, soft offset shadows and red/yellow
// satellite accents. Status colours stay semantic.
type hudPalette struct {
	capsuleBody []gradStop
	panelBody   []gradStop
	cardBody    []gradStop

	outline      color
	outlineAlpha float64
	shadow       color
	shadowAlpha  float64

	accent     color
	accentSoft color
	accentDeep color
	onAccent   color
	pop        color
	yellow     color
	onYellow   color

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

	logoPalette brand.MarkPalette
}

var (
	darkPalette = hudPalette{
		capsuleBody:   flat(rgb(19, 37, 60), 1),
		panelBody:     flat(rgb(14, 27, 45), 1),
		cardBody:      flat(rgb(26, 48, 73), 1),
		outline:       rgb(92, 184, 240),
		outlineAlpha:  0.95,
		shadow:        rgb(5, 13, 24),
		shadowAlpha:   0.55,
		accent:        rgb(69, 182, 255),
		accentSoft:    rgb(28, 61, 90),
		accentDeep:    rgb(116, 201, 255),
		onAccent:      rgb(8, 24, 42),
		pop:           rgb(255, 111, 101),
		yellow:        rgb(255, 211, 92),
		onYellow:      rgb(20, 35, 58),
		text:          rgb(230, 242, 255),
		muted:         rgb(169, 193, 222),
		dim:           rgb(151, 176, 207),
		ink:           rgb(11, 22, 38),
		divider:       rgb(146, 190, 232),
		dividerAlpha:  0.22,
		rowHover:      rgb(69, 182, 255),
		rowHoverAlpha: 0.16,
		amberText:     rgb(255, 207, 122),
		cyanText:      rgb(143, 211, 255),
		greenText:     rgb(134, 227, 176),
		redText:       rgb(255, 157, 157),
		denyBG:        flat(rgb(58, 31, 42), 1),
		denyHoverBG:   flat(rgb(80, 42, 55), 1),
		denyText:      rgb(255, 194, 194),
		pillBG:        rgb(59, 49, 18),
		pillAlpha:     0.95,
		pillText:      rgb(255, 224, 138),
		logoPalette: brand.MarkPalette{
			Body: brand.MarkRGB{R: 69, G: 182, B: 255},
			Ink:  brand.MarkRGB{R: 11, G: 22, B: 38},
			Dot:  brand.MarkRGB{R: 255, G: 211, B: 92},
		},
	}

	lightPalette = hudPalette{
		capsuleBody:   flat(rgb(255, 255, 255), 1),
		panelBody:     flat(rgb(234, 244, 252), 1),
		cardBody:      flat(rgb(255, 255, 255), 1),
		outline:       rgb(27, 90, 143),
		outlineAlpha:  1,
		shadow:        rgb(174, 210, 236),
		shadowAlpha:   1,
		accent:        rgb(15, 117, 184),
		accentSoft:    rgb(191, 230, 251),
		accentDeep:    rgb(11, 95, 153),
		onAccent:      rgb(255, 255, 255),
		pop:           rgb(207, 61, 53),
		yellow:        rgb(255, 207, 63),
		onYellow:      rgb(20, 35, 58),
		text:          rgb(22, 38, 61),
		muted:         rgb(66, 83, 110),
		dim:           rgb(70, 89, 120),
		ink:           rgb(15, 27, 46),
		divider:       rgb(27, 90, 143),
		dividerAlpha:  0.16,
		rowHover:      rgb(15, 117, 184),
		rowHoverAlpha: 0.12,
		amberText:     rgb(138, 74, 8),
		cyanText:      rgb(10, 95, 142),
		greenText:     rgb(12, 94, 51),
		redText:       rgb(179, 38, 30),
		denyBG:        flat(rgb(253, 226, 222), 1),
		denyHoverBG:   flat(rgb(249, 205, 199), 1),
		denyText:      rgb(143, 29, 23),
		pillBG:        rgb(253, 233, 184),
		pillAlpha:     0.95,
		pillText:      rgb(122, 63, 10),
		logoPalette: brand.MarkPalette{
			Body: brand.MarkRGB{R: 30, G: 155, B: 230},
			Ink:  brand.MarkRGB{R: 15, G: 27, B: 46},
			Dot:  brand.MarkRGB{R: 255, G: 207, B: 63},
		},
	}

	warmPalette = hudPalette{
		capsuleBody:   flat(rgb(251, 243, 223), 1),
		panelBody:     flat(rgb(241, 230, 203), 1),
		cardBody:      flat(rgb(255, 250, 240), 1),
		outline:       rgb(36, 87, 125),
		outlineAlpha:  1,
		shadow:        rgb(213, 192, 150),
		shadowAlpha:   1,
		accent:        rgb(27, 120, 181),
		accentSoft:    rgb(201, 224, 236),
		accentDeep:    rgb(21, 95, 148),
		onAccent:      rgb(255, 255, 255),
		pop:           rgb(191, 58, 46),
		yellow:        rgb(255, 207, 63),
		onYellow:      rgb(20, 35, 58),
		text:          rgb(51, 41, 28),
		muted:         rgb(87, 72, 56),
		dim:           rgb(92, 77, 59),
		ink:           rgb(34, 26, 17),
		divider:       rgb(36, 87, 125),
		dividerAlpha:  0.18,
		rowHover:      rgb(27, 120, 181),
		rowHoverAlpha: 0.12,
		amberText:     rgb(138, 67, 7),
		cyanText:      rgb(10, 92, 130),
		greenText:     rgb(13, 99, 55),
		redText:       rgb(165, 40, 29),
		denyBG:        flat(rgb(248, 221, 210), 1),
		denyHoverBG:   flat(rgb(243, 201, 188), 1),
		denyText:      rgb(138, 30, 22),
		pillBG:        rgb(249, 227, 176),
		pillAlpha:     0.95,
		pillText:      rgb(110, 58, 14),
		logoPalette: brand.MarkPalette{
			Body: brand.MarkRGB{R: 27, G: 134, B: 201},
			Ink:  brand.MarkRGB{R: 34, G: 26, B: 17},
			Dot:  brand.MarkRGB{R: 255, G: 207, B: 63},
		},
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
