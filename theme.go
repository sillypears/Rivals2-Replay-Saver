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

var (
	accent      = color.NRGBA{R: 0x7c, G: 0x5c, B: 0xff, A: 0xff}
	darkBg      = color.NRGBA{R: 0x14, G: 0x15, B: 0x1b, A: 0xff}
	darkSurface = color.NRGBA{R: 0x1e, G: 0x20, B: 0x29, A: 0xff}
	darkInput   = color.NRGBA{R: 0x26, G: 0x29, B: 0x34, A: 0xff}
	lightBg     = color.NRGBA{R: 0xf4, G: 0xf5, B: 0xf8, A: 0xff}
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
			return color.NRGBA{R: 0x5a, G: 0x5f, B: 0x70, A: 0xff}
		}
		return color.NRGBA{R: 0xb4, G: 0xb8, B: 0xc4, A: 0xff}
	case theme.ColorNameSuccess:
		return successCol
	case theme.ColorNameDisabled:
		if dark {
			return color.NRGBA{R: 0x8a, G: 0x8f, B: 0x9e, A: 0xff}
		}
		return color.NRGBA{R: 0x86, G: 0x8b, B: 0x98, A: 0xff}
	case theme.ColorNamePlaceHolder:
		if dark {
			return color.NRGBA{R: 0x9a, G: 0x9f, B: 0xae, A: 0xff}
		}
		return color.NRGBA{R: 0x6e, G: 0x73, B: 0x80, A: 0xff}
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
		return color.NRGBA{R: 0xee, G: 0xef, B: 0xf4, A: 0xff}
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

// cardColor is the background of the panels that group the window's sections.
func cardColor(v fyne.ThemeVariant) color.Color {
	if v == theme.VariantDark {
		return darkSurface
	}
	return white
}
