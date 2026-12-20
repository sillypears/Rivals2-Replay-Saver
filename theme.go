package main

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

// appTheme is Fyne's default theme with a violet accent, rounder corners and
// roomier spacing. Light or dark follows the operating system setting.
type appTheme struct{ fyne.Theme }

func newAppTheme() fyne.Theme { return appTheme{theme.DefaultTheme()} }

// Palette: blue #2861ef, orange #d67500 accents, off-white #d1e1fc.
var (
	accent      = color.NRGBA{R: 0x28, G: 0x61, B: 0xef, A: 0xff}
	orange      = color.NRGBA{R: 0xd6, G: 0x75, B: 0x00, A: 0xff}
	offwhite    = color.NRGBA{R: 0xd1, G: 0xe1, B: 0xfc, A: 0xff}
	navyText    = color.NRGBA{R: 0x0f, G: 0x1b, B: 0x33, A: 0xff}
	darkBg      = color.NRGBA{R: 0x0b, G: 0x12, B: 0x20, A: 0xff}
	darkSurface = color.NRGBA{R: 0x13, G: 0x1c, B: 0x2e, A: 0xff}
	darkInput   = color.NRGBA{R: 0x1c, G: 0x29, B: 0x42, A: 0xff}
	lightBg     = color.NRGBA{R: 0xed, G: 0xf3, B: 0xfe, A: 0xff}
	white       = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
	successCol  = color.NRGBA{R: 0x22, G: 0xc5, B: 0x5e, A: 0xff}
)

func (t appTheme) Color(n fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	dark := v == theme.VariantDark
	switch n {
	case theme.ColorNamePrimary, theme.ColorNameHyperlink:
		return accent
	case theme.ColorNameFocus:
		return color.NRGBA{R: accent.R, G: accent.G, B: accent.B, A: 0x55}
	case theme.ColorNameInputBorder:
		if dark {
			return color.NRGBA{R: 0x3a, G: 0x4d, B: 0x75, A: 0xff}
		}
		return color.NRGBA{R: 0xa9, G: 0xbf, B: 0xe6, A: 0xff}
	case theme.ColorNameSeparator:
		if dark {
			return color.NRGBA{R: 0x24, G: 0x33, B: 0x52, A: 0xff}
		}
		return offwhite
	case theme.ColorNameSuccess:
		return successCol
	case theme.ColorNameWarning:
		return orange
	case theme.ColorNameForegroundOnWarning:
		return color.NRGBA{R: 0x10, G: 0x21, B: 0x3f, A: 0xff}
	case theme.ColorNameForegroundOnPrimary:
		return white
	case theme.ColorNameForeground:
		if dark {
			return offwhite
		}
		return navyText
	case theme.ColorNameDisabled:
		if dark {
			return color.NRGBA{R: 0x7d, G: 0x91, B: 0xb5, A: 0xff}
		}
		return color.NRGBA{R: 0x7a, G: 0x8b, B: 0xab, A: 0xff}
	case theme.ColorNamePlaceHolder:
		if dark {
			return color.NRGBA{R: 0x8e, G: 0xa3, B: 0xc7, A: 0xff}
		}
		return color.NRGBA{R: 0x5a, G: 0x6b, B: 0x8c, A: 0xff}
	case theme.ColorNameBackground:
		if dark {
			return darkBg
		}
		return lightBg
	case theme.ColorNameHeaderBackground, theme.ColorNameMenuBackground, theme.ColorNameOverlayBackground:
		if dark {
			return darkSurface
		}
		return white
	case theme.ColorNameInputBackground:
		if dark {
			return darkInput
		}
		return color.NRGBA{R: 0xe4, G: 0xed, B: 0xfd, A: 0xff}
	}
	return t.Theme.Color(n, v)
}

func (t appTheme) Size(n fyne.ThemeSizeName) float32 {
	switch n {
	case theme.SizeNameInputRadius, theme.SizeNameSelectionRadius, theme.SizeNameButtonRadius:
		return 8
	case theme.SizeNamePadding:
		return 5
	case theme.SizeNameInnerPadding:
		return 10
	case theme.SizeNameHeadingText:
		return 22
	}
	return t.Theme.Size(n)
}

// cardStroke outlines the panels.
func cardStroke(v fyne.ThemeVariant) color.Color {
	if v == theme.VariantDark {
		return color.NRGBA{R: 0x24, G: 0x33, B: 0x52, A: 0xff}
	}
	return offwhite
}

// cardColor is the background of the panels that group the window's sections.
func cardColor(v fyne.ThemeVariant) color.Color {
	if v == theme.VariantDark {
		return darkSurface
	}
	return white
}
