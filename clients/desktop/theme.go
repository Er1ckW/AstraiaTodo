package main

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Things 3 & Notion Calendar signature jewel-tone accent palette.
var (
	thingsBlue      = s.Hex("#2E7CF6")
	thingsGold      = s.Hex("#F5B700")
	thingsCoral     = s.Hex("#EE4B6A")
	thingsTeal      = s.Hex("#1AA6B7")
	thingsGreen     = s.Hex("#2BB673")
	notionCalRed    = s.Hex("#EB5757")
	notionCalBlue   = s.Hex("#2F80ED")
	notionCalPurple = s.LightDark(s.Hex("#7C5CFA"), s.Hex("#9D86FF"))

	thingsRowSelectedBg = s.LightDark(s.Hex("#EAF2FF"), s.Hex("#20324D"))
	thingsPillBg        = s.LightDark(s.Hex("#EEF3FB"), s.Hex("#232C3B"))
	thingsTagPillBg     = s.LightDark(s.Hex("#EDF7F1"), s.Hex("#1E3329"))
	thingsWarnPillBg    = s.LightDark(s.Hex("#FFF4E5"), s.Hex("#382A14"))
	thingsBlockedPillBg = s.LightDark(s.Hex("#FFF1F2"), s.Hex("#3A1E22"))
	thingsExpandCardBg  = s.LightDark(s.Hex("#FAFBFC"), s.Hex("#1E232B"))

	// Notion Calendar-inspired timeline surface & grid palette.
	thingsTodayColBg        = s.LightDark(s.RGBA(235, 87, 87, 0.018), s.RGBA(235, 87, 87, 0.03))
	thingsEventCardBg       = s.LightDark(s.Hex("#EBF3FE"), s.Hex("#1E2E45"))
	thingsTimeBlockCardBg   = s.LightDark(s.Hex("#E8F7EE"), s.Hex("#183124"))
	thingsSubEventCardBg    = s.LightDark(s.Hex("#F3F0FF"), s.Hex("#27213B"))
	thingsSubAccent         = notionCalPurple
	thingsCoralMuted        = s.LightDark(s.Hex("#8FAED4"), s.Hex("#5B7496"))
	thingsGreenMuted        = s.LightDark(s.Hex("#8DBFA3"), s.Hex("#4B6E59"))
	thingsAmberMuted        = s.LightDark(s.Hex("#CFC5B2"), s.Hex("#5B5344"))
	thingsEventPastBg       = s.LightDark(s.Hex("#F3F5F8"), s.Hex("#20242C"))
	thingsTimeBlockPastBg   = s.LightDark(s.Hex("#F1F5F3"), s.Hex("#1D2521"))
	thingsSubPastBg         = s.LightDark(s.Hex("#F5F4FA"), s.Hex("#201E28"))
	thingsDueActiveBg       = s.LightDark(s.Hex("#FFF7E6"), s.Hex("#302615"))
	thingsDueOverdueBg      = s.LightDark(s.Hex("#FEF0F0"), s.Hex("#3B1F22"))
	thingsDueResolvedBg     = s.LightDark(s.Hex("#F5F6F8"), s.Hex("#1E2229"))
	thingsPastColBg         = s.LightDark(s.RGBA(148, 163, 184, 0.045), s.RGBA(15, 23, 42, 0.22))
	thingsPastTimeWash      = s.LightDark(s.RGBA(148, 163, 184, 0.065), s.RGBA(15, 23, 42, 0.28))
	thingsDragPreviewBg     = s.LightDark(s.RGBA(47, 128, 237, 0.14), s.RGBA(76, 150, 255, 0.22))
	thingsHourLineColor     = s.LightDark(s.Hex("#EBEBEF"), s.Hex("#2A2D35"))
	thingsHalfHourLineColor = s.LightDark(s.Hex("#F6F6F8"), s.Hex("#21242B"))

	// Subtle elevated Things-style card surface.
	thingsCardStyle = s.Of(
		s.Background(s.Palette.Background),
		s.Radius(10),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 6, Color: s.RGBA(15, 23, 42, 0.06)}),
	)

	thingsPillStyle = s.Of(
		s.Padding(3, 8),
		s.Radius(12),
		s.Background(thingsPillBg),
		s.FontSize(11),
		s.FontWeight(s.Medium),
	)
)

// ThingsLightTheme returns a warm, luminous Things 3-inspired light theme.
func ThingsLightTheme() *ui.Theme {
	t := ui.LightTheme()
	t.Background = s.Hex("#FFFFFF")
	t.Surface = s.Hex("#F5F6F8")
	t.SurfaceHover = s.Hex("#ECEFF3")
	t.SurfacePressed = s.Hex("#E2E6EC")
	t.Border = s.Hex("#E6E9EF")
	t.BorderStrong = s.Hex("#C8D0DC")
	t.Text = s.Hex("#1D232A")
	t.TextMuted = s.Hex("#7A8594")
	t.Accent = thingsBlue
	t.AccentHover = s.Hex("#1E6CE6")
	t.AccentPressed = s.Hex("#155AD0")
	t.AccentText = s.Hex("#FFFFFF")
	t.InactiveAccent = s.Hex("#9AA5B4")
	t.Danger = s.Hex("#E5484D")
	t.Warning = s.Hex("#E69900")
	t.Success = thingsGreen
	t.Selection = s.RGBA(46, 124, 246, 0.16)
	t.Focus = s.RGBA(46, 124, 246, 0.55)
	t.Scrollbar = s.RGBA(29, 35, 42, 0.22)
	t.Radius = 8
	t.FontSize = 13.5
	t.Spacing = 4
	return t
}

// ThingsDarkTheme returns a refined deep-slate Things 3-inspired dark theme.
func ThingsDarkTheme() *ui.Theme {
	t := ui.DarkTheme()
	t.Background = s.Hex("#1C1F24")
	t.Surface = s.Hex("#171A1F")
	t.SurfaceHover = s.Hex("#252A32")
	t.SurfacePressed = s.Hex("#2E3440")
	t.Border = s.Hex("#2C323C")
	t.BorderStrong = s.Hex("#454F5E")
	t.Text = s.Hex("#EDF0F5")
	t.TextMuted = s.Hex("#8E99A8")
	t.Accent = s.Hex("#4C96FF")
	t.AccentHover = s.Hex("#6AA7FF")
	t.AccentPressed = s.Hex("#3682F5")
	t.AccentText = s.Hex("#FFFFFF")
	t.InactiveAccent = s.Hex("#647082")
	t.Danger = s.Hex("#F26368")
	t.Warning = thingsGold
	t.Success = s.Hex("#38C984")
	t.Selection = s.RGBA(76, 150, 255, 0.26)
	t.Focus = s.RGBA(76, 150, 255, 0.55)
	t.Scrollbar = s.RGBA(237, 240, 245, 0.24)
	t.Radius = 8
	t.FontSize = 13.5
	t.Spacing = 4
	return t
}

// calendarAccentAndTint converts a #RRGGBB hex color into a Notion Calendar-style
// strong accent left-bar color and soft translucent tint background for light & dark themes.
func calendarAccentAndTint(hexColor string) (accent s.Color, bg s.Color) {
	h := strings.TrimPrefix(strings.TrimSpace(hexColor), "#")
	if len(h) != 6 {
		return notionCalBlue, thingsEventCardBg
	}
	var r, g, b uint8
	if _, err := fmt.Sscanf(h, "%02x%02x%02x", &r, &g, &b); err != nil {
		return notionCalBlue, thingsEventCardBg
	}
	return s.Hex("#" + h), s.LightDark(s.RGBA(r, g, b, 0.13), s.RGBA(r, g, b, 0.24))
}

var calendarColorSwatches = []string{
	"#2F80ED", // Notion Calendar Blue
	"#7C5CFA", // Subscription Purple
	"#EE4B6A", // Coral
	"#2BB673", // Green
	"#F5B700", // Gold
	"#1AA6B7", // Teal
	"#8E8E93", // Neutral Gray
}
