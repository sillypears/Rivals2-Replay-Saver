package main

import (
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
)

type forcedVariant struct {
	fyne.Theme
	v fyne.ThemeVariant
}

func (f forcedVariant) Color(n fyne.ThemeColorName, _ fyne.ThemeVariant) color.Color {
	return f.Theme.Color(n, f.v)
}

type forcedSettings struct {
	fyne.Settings
	v fyne.ThemeVariant
}

func (f forcedSettings) ThemeVariant() fyne.ThemeVariant { return f.v }

type forcedApp struct {
	fyne.App
	s fyne.Settings
}

func (f forcedApp) Settings() fyne.Settings { return f.s }

func TestScreenshot(t *testing.T) {
	dir := os.Getenv("SCREENSHOT_DIR")
	if dir == "" {
		t.Skip("set SCREENSHOT_DIR to render screenshots")
	}
	for name, v := range map[string]fyne.ThemeVariant{"light": theme.VariantLight, "dark": theme.VariantDark} {
		a := test.NewTempApp(t)
		a.Settings().SetTheme(forcedVariant{newAppTheme(), v})
		cfg := defaultConfig()
		cfg.Station = "station1"
		cfg.Source = `C:\Users\player\AppData\Local\Rivals2\Saved\Replays`
		cfg.Dest = `\\nas\replays`
		u := &ui{app: forcedApp{a, forcedSettings{a.Settings(), v}}, cfg: cfg}
		w := test.NewWindow(u.build())
		u.win = w
		w.Resize(fyne.NewSize(1040, 820))

		u.log(logInfo, `Settings file: C:\Tools\ReplaySaver\config.ini`)
		u.log(logInfo, `Watching C:\Users\player\AppData\Local\Rivals2\Saved\Replays`)
		u.log(logInfo, `Copying to \\nas\replays\station1`)
		u.log(logInfo, "Ignoring 147 replays already in the folder; waiting for new games")
		u.log(logOK, `Copied 2026-12-20_11-14-10-375-Player1(Lox)-Player2(Oly)-Game1.rpl -> \\nas\replays\station1\2026-12-20_11-14-10-375-Player1(Lox)-Player2(Oly)-Game1.rpl (6.2 MB)`)
		u.log(logErr, `FAILED 2026-12-20_11-20-06-370-Player1(Lox)-Player2(Bur)-Game2.rpl: open \\nas\replays\station1: network path not found (will retry)`)
		u.log(logOK, `Copied 2026-12-20_11-20-06-370-Player1(Lox)-Player2(Bur)-Game2.rpl -> \\nas\replays\station1\2026-12-20_11-20-06-370-Player1(Lox)-Player2(Bur)-Game2.rpl (7.1 MB)`)
		u.setWatching(true)
		u.copiedCount.SetText("2")
		u.lastCopy.SetText("11:20:14")

		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		png.Encode(f, w.Canvas().Capture())
		f.Close()
	}
}
