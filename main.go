package main

import (
	"context"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

const (
	appTitle    = "Rivals 2 Replay Saver"
	maxLogLines = 2000
	exampleName = "2026-12-08_11-14-10-375-Player1(Lox)-Player2(Bur)-Game1.rpl"
)

type logKind int

const (
	logInfo logKind = iota
	logOK
	logErr
)

type ui struct {
	app fyne.App
	win fyne.Window
	cfg Config

	station, source, dest    *widget.Entry
	sourceBrowse, destBrowse *widget.Button
	existing, auto, tray     *widget.Check
	preview                  *widget.Label

	statusDot   *canvas.Circle
	statusText  *widget.Label
	startStop   *widget.Button
	copiedCount *widget.Label
	lastCopy    *widget.Label
	copied      int

	logGrid   *widget.TextGrid
	logScroll *container.Scroll

	// System tray (nil when the desktop has no tray support).
	desk         desktop.App
	trayMenu     *fyne.Menu
	trayToggle   *fyne.MenuItem
	toldAboutBar bool

	cancel context.CancelFunc
	done   chan struct{}
}

func main() {
	a := app.NewWithID("io.github.sillypears.rivals2replaysaver")
	a.Settings().SetTheme(newAppTheme())
	a.SetIcon(iconActive)
	w := a.NewWindow(appTitle)
	cfg, cfgErr := loadConfig()
	u := &ui{app: a, win: w, cfg: cfg}
	w.SetContent(u.build())
	w.Resize(fyne.NewSize(1040, 820))
	u.setupTray()

	w.SetCloseIntercept(func() {
		if u.desk == nil {
			u.quit()
			return
		}
		u.saveNow()
		w.Hide()
		if !u.toldAboutBar {
			u.toldAboutBar = true
			a.SendNotification(fyne.NewNotification(appTitle,
				"Still running in the system tray. Right-click the tray icon to quit."))
		}
	})

	if u.cfg.created {
		u.log(logInfo, "Created settings file: %s", u.cfg.path)
	} else {
		u.log(logInfo, "Settings file: %s", u.cfg.path)
	}
	if cfgErr != nil {
		u.log(logErr, "Problem in settings file: %v", cfgErr)
	}
	ready := u.validate() == nil
	if u.cfg.AutoStart && ready {
		u.start()
	}
	if u.cfg.StartInTray && ready && u.desk != nil {
		a.Run() // window stays hidden until opened from the tray
	} else {
		w.ShowAndRun()
	}
}

func (u *ui) setupTray() {
	desk, ok := u.app.(desktop.App)
	if !ok {
		return
	}
	u.desk = desk
	u.trayToggle = fyne.NewMenuItem("Start watching", u.toggle)
	quit := fyne.NewMenuItem("Quit", u.quit)
	quit.IsQuit = true
	u.trayMenu = fyne.NewMenu(appTitle,
		fyne.NewMenuItem("Show window", u.show),
		u.trayToggle,
		fyne.NewMenuItemSeparator(),
		quit,
	)
	desk.SetSystemTrayMenu(u.trayMenu)
	desk.SetSystemTrayIcon(iconIdle)
	desk.SetSystemTrayWindow(u.win)
}

func (u *ui) show() {
	u.win.Show()
	u.win.RequestFocus()
}

func (u *ui) quit() {
	u.readForm()
	if err := saveConfig(u.cfg); err != nil {
		fmt.Fprintln(os.Stderr, "could not save settings:", err)
	}
	if u.cancel != nil {
		u.cancel()
		<-u.done // don't leave a half-copied .partial file behind
	}
	u.app.Quit()
}

// ---- layout ---------------------------------------------------------------

func (u *ui) build() fyne.CanvasObject {
	u.station = widget.NewEntry()
	u.station.SetText(u.cfg.Station)
	u.station.SetPlaceHolder("e.g. station1")

	u.source = widget.NewEntry()
	u.source.SetText(u.cfg.Source)
	u.sourceBrowse = widget.NewButtonWithIcon("", theme.FolderOpenIcon(), func() { u.browse(u.source) })

	u.dest = widget.NewEntry()
	u.dest.SetText(u.cfg.Dest)
	u.dest.SetPlaceHolder(`e.g. \\nas\replays   Z:\replays   /mnt/replays`)
	u.destBrowse = widget.NewButtonWithIcon("", theme.FolderOpenIcon(), func() { u.browse(u.dest) })

	u.existing = widget.NewCheck("Also copy replays already there", nil)
	u.existing.SetChecked(u.cfg.CopyExisting)
	u.auto = widget.NewCheck("Start watching on launch", nil)
	u.auto.SetChecked(u.cfg.AutoStart)
	u.tray = widget.NewCheck("Launch hidden in the tray", nil)
	u.tray.SetChecked(u.cfg.StartInTray)
	// These two only matter at the next launch, so they stay editable while watching.
	for _, c := range []*widget.Check{u.auto, u.tray} {
		c.OnChanged = func(bool) { u.saveNow() }
	}

	u.preview = widget.NewLabel("")
	u.preview.TextStyle = fyne.TextStyle{Monospace: true}
	u.preview.Wrapping = fyne.TextWrapBreak
	refresh := func() { u.readForm(); u.updatePreview() }
	for _, e := range []*widget.Entry{u.station, u.source, u.dest} {
		e.OnChanged = func(string) { refresh() }
	}
	u.updatePreview()

	settings := u.panel("Settings",
		widget.NewForm(
			widget.NewFormItem("Station name", u.station),
			widget.NewFormItem("Replay folder", container.NewBorder(nil, nil, nil, u.sourceBrowse, u.source)),
			widget.NewFormItem("Copy to", container.NewBorder(nil, nil, nil, u.destBrowse, u.dest)),
			widget.NewFormItem("Saved as", u.preview),
		),
		widget.NewSeparator(),
		container.NewGridWithColumns(3, u.existing, u.auto, u.tray),
	)

	u.logGrid = widget.NewTextGrid()
	u.logGrid.Scroll = fyne.ScrollNone
	u.logScroll = container.NewScroll(u.logGrid)
	activity := u.card(container.NewBorder(heading("Activity"), nil, nil, nil, u.logScroll))

	return container.NewBorder(
		container.NewVBox(u.header(), u.tiles(), settings),
		nil, nil, nil,
		activity,
	)
}

func (u *ui) header() fyne.CanvasObject {
	icon := canvas.NewImageFromResource(iconActive)
	icon.FillMode = canvas.ImageFillContain
	icon.SetMinSize(fyne.NewSize(44, 44))

	title := widget.NewLabel(appTitle)
	title.TextStyle.Bold = true
	title.SizeName = theme.SizeNameHeadingText
	tagline := subtle("Hello.")

	u.startStop = widget.NewButtonWithIcon("Start watching", theme.MediaPlayIcon(), u.toggle)
	u.startStop.Importance = widget.HighImportance

	text := container.New(layout.NewCustomPaddedVBoxLayout(-8), title, tagline)
	left := container.NewHBox(container.NewCenter(icon), text)
	return container.New(layout.NewCustomPaddedLayout(8, 4, 12, 12),
		container.NewBorder(nil, nil, left, container.NewCenter(u.startStop)))
}

func (u *ui) tiles() fyne.CanvasObject {
	value := func(s string) *widget.Label {
		l := widget.NewLabel(s)
		l.TextStyle.Bold = true
		l.SizeName = theme.SizeNameSubHeadingText
		return l
	}
	u.statusDot = canvas.NewCircle(theme.Color(theme.ColorNameDisabled))
	u.statusText = value("Stopped")
	u.copiedCount = value("0")
	u.lastCopy = value("—")

	dot := container.NewCenter(container.NewGridWrap(fyne.NewSize(10, 10), u.statusDot))
	tile := func(label string, v fyne.CanvasObject) fyne.CanvasObject {
		return u.card(container.New(layout.NewCustomPaddedVBoxLayout(-10), subtle(label), v))
	}
	return container.NewGridWithColumns(3,
		tile("Status", container.NewHBox(dot, u.statusText)),
		tile("Copied this session", u.copiedCount),
		tile("Last copy", u.lastCopy),
	)
}

// card is a rounded panel that groups part of the window.
func (u *ui) card(content fyne.CanvasObject) fyne.CanvasObject {
	bg := canvas.NewRectangle(cardColor(u.app.Settings().ThemeVariant()))
	bg.CornerRadius = 12
	bg.StrokeColor = color.NRGBA{R: 0x80, G: 0x80, B: 0x90, A: 0x30}
	bg.StrokeWidth = 1
	inner := container.New(layout.NewCustomPaddedLayout(6, 6, 12, 12), content)
	return container.NewPadded(container.NewStack(bg, inner))
}

func (u *ui) panel(title string, rows ...fyne.CanvasObject) fyne.CanvasObject {
	return u.card(container.NewVBox(append([]fyne.CanvasObject{heading(title)}, rows...)...))
}

func heading(s string) fyne.CanvasObject {
	l := widget.NewLabel(s)
	l.TextStyle.Bold = true
	return l
}

func subtle(s string) *widget.Label {
	l := widget.NewLabel(s)
	l.Importance = widget.LowImportance
	return l
}

// ---- behaviour ------------------------------------------------------------

func (u *ui) readForm() {
	u.cfg.Station = sanitizeStation(u.station.Text)
	u.cfg.Source = strings.TrimSpace(u.source.Text)
	u.cfg.Dest = strings.TrimSpace(u.dest.Text)
	u.cfg.CopyExisting = u.existing.Checked
	u.cfg.AutoStart = u.auto.Checked
	u.cfg.StartInTray = u.tray.Checked
}

func (u *ui) saveNow() {
	u.readForm()
	if err := saveConfig(u.cfg); err != nil {
		u.log(logErr, "Could not save settings: %v", err)
	}
}

func (u *ui) options() Options {
	return Options{
		Source:       u.cfg.Source,
		Dest:         u.cfg.Dest,
		Station:      u.cfg.Station,
		CopyExisting: u.cfg.CopyExisting,
	}
}

func (u *ui) updatePreview() {
	if u.cfg.Dest == "" {
		u.preview.SetText("(choose a folder to copy to)")
		return
	}
	u.preview.SetText(filepath.Join(u.options().DestDir(), exampleName))
}

func (u *ui) validate() error {
	c := u.cfg
	switch {
	case c.Source == "":
		return fmt.Errorf("choose the folder Rivals 2 saves replays in")
	case c.Dest == "":
		return fmt.Errorf("choose a folder to copy replays to")
	case c.Station == "":
		return fmt.Errorf("enter a station name (it becomes the folder name)")
	case sameDir(c.Source, u.options().DestDir()):
		return fmt.Errorf("the copy-to folder must be different from the replay folder")
	}
	return nil
}

func sameDir(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if strings.EqualFold(a, b) {
		return true
	}
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(ia, ib)
}

func (u *ui) browse(target *widget.Entry) {
	d := dialog.NewFolderOpen(func(dir fyne.ListableURI, err error) {
		if err == nil && dir != nil {
			target.SetText(dir.Path())
		}
	}, u.win)
	if p := strings.TrimSpace(target.Text); p != "" {
		if loc, err := storage.ListerForURI(storage.NewFileURI(p)); err == nil {
			d.SetLocation(loc)
		}
	}
	d.Resize(fyne.NewSize(820, 580))
	d.Show()
}

func (u *ui) toggle() {
	if u.cancel != nil {
		u.stop()
		return
	}
	u.readForm()
	if err := u.validate(); err != nil {
		u.show()
		dialog.ShowError(err, u.win)
		return
	}
	u.saveNow()
	u.start()
}

func (u *ui) setFormEnabled(on bool) {
	for _, d := range []fyne.Disableable{
		u.station, u.source, u.dest, u.sourceBrowse, u.destBrowse,
		u.existing,
	} {
		if on {
			d.Enable()
		} else {
			d.Disable()
		}
	}
}

func (u *ui) setStatus(text string, c color.Color) {
	u.statusText.SetText(text)
	u.statusDot.FillColor = c
	u.statusDot.Refresh()
}

func (u *ui) setWatching(on bool) {
	if on {
		u.startStop.SetText("Stop watching")
		u.startStop.SetIcon(theme.MediaStopIcon())
		u.startStop.Importance = widget.DangerImportance
		u.setStatus("Watching", theme.Color(theme.ColorNameSuccess))
	} else {
		u.startStop.SetText("Start watching")
		u.startStop.SetIcon(theme.MediaPlayIcon())
		u.startStop.Importance = widget.HighImportance
		u.setStatus("Stopped", theme.Color(theme.ColorNameDisabled))
	}
	u.startStop.Refresh()
	u.setFormEnabled(!on)
	if u.desk != nil {
		u.trayToggle.Label = u.startStop.Text
		u.trayMenu.Refresh()
		if on {
			u.desk.SetSystemTrayIcon(iconActive)
		} else {
			u.desk.SetSystemTrayIcon(iconIdle)
		}
	}
}

func (u *ui) start() {
	opts := u.options()
	ctx, cancel := context.WithCancel(context.Background())
	u.cancel, u.done = cancel, make(chan struct{})
	u.setWatching(true)
	u.log(logInfo, "Watching %s", opts.Source)
	u.log(logInfo, "Copying to %s", opts.DestDir())

	w := NewWatcher(opts, func(format string, args ...any) {
		msg := fmt.Sprintf(format, args...)
		kind := logInfo
		switch {
		case strings.HasPrefix(msg, "Copied"), strings.HasPrefix(msg, "Updated"):
			kind = logOK
		case strings.HasPrefix(msg, "FAILED"), strings.HasPrefix(msg, "Cannot"), strings.HasPrefix(msg, "Could not"):
			kind = logErr
		}
		fyne.Do(func() { u.log(kind, "%s", msg) })
	})
	w.OnCopied = func(string) {
		fyne.Do(func() {
			u.copied++
			u.copiedCount.SetText(fmt.Sprint(u.copied))
			u.lastCopy.SetText(time.Now().Format("15:04:05"))
		})
	}
	done := u.done
	go func() {
		defer close(done)
		w.Run(ctx)
	}()
}

func (u *ui) stop() {
	u.cancel()
	done := u.done
	u.cancel, u.done = nil, nil
	u.startStop.Disable()
	if u.trayToggle != nil {
		u.trayToggle.Disabled = true
		u.trayMenu.Refresh()
	}
	u.setStatus("Stopping…", theme.Color(theme.ColorNameWarning))
	go func() {
		<-done // let an in-progress copy finish before allowing a restart
		fyne.Do(func() {
			u.log(logInfo, "Stopped")
			u.setWatching(false)
			u.startStop.Enable()
			if u.trayToggle != nil {
				u.trayToggle.Disabled = false
				u.trayMenu.Refresh()
			}
		})
	}()
}

// log appends a line to the activity view. Call only from the UI goroutine.
func (u *ui) log(kind logKind, format string, args ...any) {
	line := time.Now().Format("15:04:05  ") + fmt.Sprintf(format, args...)
	u.logGrid.Append(line)
	if extra := len(u.logGrid.Rows) - maxLogLines; extra > 0 {
		u.logGrid.Rows = u.logGrid.Rows[extra:]
	}
	var fg color.Color
	switch kind {
	case logOK:
		fg = theme.Color(theme.ColorNameSuccess)
	case logErr:
		fg = theme.Color(theme.ColorNameError)
	}
	if fg != nil {
		u.logGrid.SetRowStyle(len(u.logGrid.Rows)-1, &widget.CustomTextGridStyle{FGColor: fg})
	}
	u.logScroll.ScrollToBottom()
}
