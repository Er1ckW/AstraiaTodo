package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Things 3 signature jewel-tone accent palette.
var (
	thingsBlue  = s.Hex("#2E7CF6")
	thingsGold  = s.Hex("#F5B700")
	thingsCoral = s.Hex("#EE4B6A")
	thingsTeal  = s.Hex("#1AA6B7")
	thingsGreen = s.Hex("#2BB673")

	thingsRowSelectedBg = s.LightDark(s.Hex("#EAF2FF"), s.Hex("#20324D"))
	thingsPillBg        = s.LightDark(s.Hex("#EEF3FB"), s.Hex("#232C3B"))
	thingsTagPillBg     = s.LightDark(s.Hex("#EDF7F1"), s.Hex("#1E3329"))
	thingsWarnPillBg    = s.LightDark(s.Hex("#FFF4E5"), s.Hex("#382A14"))
	thingsBlockedPillBg = s.LightDark(s.Hex("#FFF1F2"), s.Hex("#3A1E22"))
	thingsExpandCardBg  = s.LightDark(s.Hex("#FAFBFC"), s.Hex("#1E232B"))

	// Timeline surface & grid palette.
	thingsTodayColBg        = s.LightDark(s.RGBA(46, 124, 246, 0.03), s.RGBA(76, 150, 255, 0.05))
	thingsEventCardBg       = s.LightDark(s.Hex("#FFF2F5"), s.Hex("#361E26"))
	thingsTimeBlockCardBg   = s.LightDark(s.Hex("#ECF9F2"), s.Hex("#1A3327"))
	thingsSubEventCardBg    = s.LightDark(s.Hex("#EEF3F8"), s.Hex("#202833"))
	thingsSubAccent         = s.LightDark(s.Hex("#5B7FA6"), s.Hex("#7EA3CC"))
	thingsCoralMuted        = s.LightDark(s.Hex("#C79EA7"), s.Hex("#78555F"))
	thingsGreenMuted        = s.LightDark(s.Hex("#93B8A1"), s.Hex("#4B6E59"))
	thingsAmberMuted        = s.LightDark(s.Hex("#CFC5B2"), s.Hex("#5B5344"))
	thingsEventPastBg       = s.LightDark(s.Hex("#F6F2F3"), s.Hex("#252023"))
	thingsTimeBlockPastBg   = s.LightDark(s.Hex("#F2F5F3"), s.Hex("#1E2521"))
	thingsSubPastBg         = s.LightDark(s.Hex("#F5F6F8"), s.Hex("#1D2026"))
	thingsDueActiveBg       = s.LightDark(s.Hex("#FFFBF2"), s.Hex("#2C2518"))
	thingsDueOverdueBg      = s.LightDark(s.Hex("#FFF1F2"), s.Hex("#3A1E22"))
	thingsDueResolvedBg     = s.LightDark(s.Hex("#F5F6F8"), s.Hex("#1E2229"))
	thingsPastColBg         = s.LightDark(s.RGBA(148, 163, 184, 0.055), s.RGBA(15, 23, 42, 0.24))
	thingsPastTimeWash      = s.LightDark(s.RGBA(148, 163, 184, 0.085), s.RGBA(15, 23, 42, 0.30))
	thingsDragPreviewBg     = s.LightDark(s.RGBA(46, 124, 246, 0.16), s.RGBA(76, 150, 255, 0.22))
	thingsHourLineColor     = s.LightDark(s.Hex("#ECEFF4"), s.Hex("#262C36"))
	thingsHalfHourLineColor = s.LightDark(s.Hex("#F4F6F9"), s.Hex("#20252E"))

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
