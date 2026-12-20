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
	shots := map[string]struct {
		v      fyne.ThemeVariant
		server bool
	}{
		"light":  {theme.VariantLight, false},
		"dark":   {theme.VariantDark, false},
		"server": {theme.VariantDark, true},
	}
	for name, s := range shots {
		v := s.v
		a := test.NewTempApp(t)
		a.Settings().SetTheme(forcedVariant{newAppTheme(), v})
		cfg := defaultConfig()
		cfg.Station = "station1"
		cfg.Source = `C:\Users\player\AppData\Local\Rivals2\Saved\Replays`
		cfg.Dest = `\\nas\replays`
		u := &ui{app: forcedApp{a, forcedSettings{a.Settings(), v}}, cfg: cfg, server: s.server}
		w := test.NewWindow(u.build())
		u.win = w
		w.Resize(fyne.NewSize(1040, 820))
		if s.server {
			u.log(logInfo, "Web server mode: this machine hosts the replay page and does not copy replays")
			u.log(logOK, "Replay page is online at http://192.168.1.20:8080  or  http://organizer-pc:8080")
			u.log(logInfo, `Serving replays from \\nas\replays`)
			u.log(logInfo, `Using TSH theme from C:\Tools\ReplaySaver\tsh-theme\TournamentStreamHelper\layout (Rivals Weekly #12)`)
			u.log(logOK, `Downloaded station1/2026-12-20_19-11-02-981-Mossy(Lox)-Kestrel(Bur)-Game3.rpl by 192.168.1.57`)
			u.setRunning(true)
			u.stat2.SetText("148")
			u.link.SetText("192.168.1.20:8080")
			save(t, dir, name, w)
			continue
		}

		u.log(logInfo, `Settings file: C:\Tools\ReplaySaver\config.ini`)
		u.log(logInfo, `Watching C:\Users\player\AppData\Local\Rivals2\Saved\Replays`)
		u.log(logInfo, `Copying to \\nas\replays\station1`)
		u.log(logInfo, "Ignoring 147 replays already in the folder; waiting for new games")
		u.log(logOK, `Copied 2026-12-20_11-14-10-375-Player1(Lox)-Player2(Oly)-Game1.rpl -> \\nas\replays\station1\2026-12-20_11-14-10-375-Player1(Lox)-Player2(Oly)-Game1.rpl (6.2 MB)`)
		u.log(logErr, `FAILED 2026-12-20_11-20-06-370-Player1(Lox)-Player2(Bur)-Game2.rpl: open \\nas\replays\station1: network path not found (will retry)`)
		u.log(logOK, `Copied 2026-12-20_11-20-06-370-Player1(Lox)-Player2(Bur)-Game2.rpl -> \\nas\replays\station1\2026-12-20_11-20-06-370-Player1(Lox)-Player2(Bur)-Game2.rpl (7.1 MB)`)
		u.setRunning(true)
		u.stat2.SetText("2")
		u.stat3.SetText("11:20:14")
		save(t, dir, name, w)
	}
}

func save(t *testing.T, dir, name string, w fyne.Window) {
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	png.Encode(f, w.Canvas().Capture())
}
