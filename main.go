package main

import (
	"context"
	"flag"
	"fmt"
	"image/color"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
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

// ui is the main window. It runs in one of two modes: a station, which
// watches the game's replay folder and copies new replays, or the server,
// which only hosts the replay web page for the shared folder.
type ui struct {
	app    fyne.App
	win    fyne.Window
	cfg    Config
	server bool

	// Station mode.
	station, source *widget.Entry
	sourceBrowse    *widget.Button
	existing        *widget.Check
	preview         *widget.Label

	// Server mode.
	port, theme *widget.Entry
	themeBrowse *widget.Button
	link        *widget.Hyperlink

	// Both.
	dest       *widget.Entry
	destBrowse *widget.Button
	auto, tray *widget.Check

	statusDot  *canvas.Circle
	statusText *widget.Label
	startStop  *widget.Button
	stat2      *widget.Label // copied this session / replays available
	stat3      *widget.Label // last copy
	copied     int

	logGrid   *widget.TextGrid
	logScroll *container.Scroll

	// System tray (nil when the desktop has no tray support).
	desk         desktop.App
	trayMenu     *fyne.Menu
	trayToggle   *fyne.MenuItem
	trayOpenPage *fyne.MenuItem
	toldAboutBar bool

	running bool
	cancel  context.CancelFunc // stops the watcher or the server's refresh loop
	done    chan struct{}
	web     *WebServer
}

func main() {
	serverFlag := flag.Bool("server", false, "host the replay web page instead of copying replays (same as web_server = true)")
	flag.Parse()

	a := app.NewWithID("io.github.sillypears.rivals2replaysaver")
	a.Settings().SetTheme(newAppTheme())
	a.SetIcon(iconActive)
	cfg, cfgErr := loadConfig()
	u := &ui{app: a, cfg: cfg, server: cfg.WebServer || *serverFlag}
	title := appTitle
	if u.server {
		title += " — Web server"
	}
	w := a.NewWindow(title)
	u.win = w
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
	if u.server {
		u.log(logInfo, "Web server mode: this machine hosts the replay page and does not copy replays")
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
	u.trayToggle = fyne.NewMenuItem(u.verb(false), u.toggle)
	quit := fyne.NewMenuItem("Quit", u.quit)
	quit.IsQuit = true
	items := []*fyne.MenuItem{fyne.NewMenuItem("Show window", u.show)}
	if u.server {
		u.trayOpenPage = fyne.NewMenuItem("Open web page", u.openPage)
		u.trayOpenPage.Disabled = true
		items = append(items, u.trayOpenPage)
	}
	items = append(items, u.trayToggle, fyne.NewMenuItemSeparator(), quit)
	u.trayMenu = fyne.NewMenu(appTitle, items...)
	desk.SetSystemTrayMenu(u.trayMenu)
	desk.SetSystemTrayIcon(iconIdle)
	desk.SetSystemTrayWindow(u.win)
}

func (u *ui) show() {
	u.win.Show()
	u.win.RequestFocus()
}

func (u *ui) openPage() {
	if p, err := url.Parse(fmt.Sprintf("http://localhost:%d", u.cfg.WebPort)); err == nil {
		u.app.OpenURL(p)
	}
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
	if u.web != nil {
		u.web.Stop()
	}
	u.app.Quit()
}

// verb is the label of the start/stop button.
func (u *ui) verb(running bool) string {
	switch {
	case u.server && running:
		return "Stop web page"
	case u.server:
		return "Start web page"
	case running:
		return "Stop watching"
	default:
		return "Start watching"
	}
}

// ---- layout ---------------------------------------------------------------

func (u *ui) build() fyne.CanvasObject {
	u.dest = widget.NewEntry()
	u.dest.SetText(u.cfg.Dest)
	u.dest.SetPlaceHolder(`e.g. \\nas\replays   Z:\replays   /mnt/replays`)
	u.destBrowse = widget.NewButtonWithIcon("", theme.FolderOpenIcon(), func() { u.browse(u.dest) })

	u.auto = widget.NewCheck("", nil)
	u.auto.SetChecked(u.cfg.AutoStart)
	u.tray = widget.NewCheck("Launch hidden in the tray", nil)
	u.tray.SetChecked(u.cfg.StartInTray)
	// These only matter at the next launch, so they stay editable while running.
	for _, c := range []*widget.Check{u.auto, u.tray} {
		c.OnChanged = func(bool) { u.saveNow() }
	}

	var settings fyne.CanvasObject
	if u.server {
		settings = u.serverSettings()
	} else {
		settings = u.stationSettings()
	}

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

func (u *ui) stationSettings() fyne.CanvasObject {
	u.station = widget.NewEntry()
	u.station.SetText(u.cfg.Station)
	u.station.SetPlaceHolder("e.g. station1")

	u.source = widget.NewEntry()
	u.source.SetText(u.cfg.Source)
	u.sourceBrowse = widget.NewButtonWithIcon("", theme.FolderOpenIcon(), func() { u.browse(u.source) })

	u.existing = widget.NewCheck("Also copy replays already there", nil)
	u.existing.SetChecked(u.cfg.CopyExisting)
	u.auto.SetText("Start watching on launch")

	u.preview = widget.NewLabel("")
	u.preview.TextStyle = fyne.TextStyle{Monospace: true}
	u.preview.Wrapping = fyne.TextWrapBreak
	for _, e := range []*widget.Entry{u.station, u.source, u.dest} {
		e.OnChanged = func(string) { u.readForm(); u.updatePreview() }
	}
	u.updatePreview()

	return u.panel("Settings",
		widget.NewForm(
			widget.NewFormItem("Station name", u.station),
			widget.NewFormItem("Replay folder", container.NewBorder(nil, nil, nil, u.sourceBrowse, u.source)),
			widget.NewFormItem("Copy to", container.NewBorder(nil, nil, nil, u.destBrowse, u.dest)),
			widget.NewFormItem("Saved as", u.preview),
		),
		widget.NewSeparator(),
		container.NewGridWithColumns(3, u.existing, u.auto, u.tray),
	)
}

func (u *ui) serverSettings() fyne.CanvasObject {
	u.port = widget.NewEntry()
	u.port.SetText(strconv.Itoa(u.cfg.WebPort))

	u.theme = widget.NewEntry()
	u.theme.SetText(u.cfg.TSHTheme)
	u.theme.SetPlaceHolder("Blank = the " + themeDropInName + " folder next to this program")
	u.themeBrowse = widget.NewButtonWithIcon("", theme.FolderOpenIcon(), func() { u.browse(u.theme) })

	u.auto.SetText("Start web page on launch")

	return u.panel("Settings",
		widget.NewForm(
			widget.NewFormItem("Replays folder", container.NewBorder(nil, nil, nil, u.destBrowse, u.dest)),
			widget.NewFormItem("Port", container.NewBorder(nil, nil, container.NewGridWrap(fyne.NewSize(110, u.port.MinSize().Height), u.port), nil)),
			widget.NewFormItem("TSH theme", container.NewBorder(nil, nil, nil, u.themeBrowse, u.theme)),
		),
		widget.NewSeparator(),
		container.NewGridWithColumns(3, u.auto, u.tray),
	)
}

func (u *ui) header() fyne.CanvasObject {
	icon := canvas.NewImageFromResource(iconActive)
	icon.FillMode = canvas.ImageFillContain
	icon.SetMinSize(fyne.NewSize(44, 44))

	title := widget.NewLabel(appTitle)
	title.TextStyle.Bold = true
	title.SizeName = theme.SizeNameHeadingText
	tagline := subtle("Copies every finished replay to a shared folder, in a folder for each station.")
	if u.server {
		tagline = subtle("Hosts a web page where players can find and download every station's replays.")
	}

	u.startStop = widget.NewButtonWithIcon(u.verb(false), theme.MediaPlayIcon(), u.toggle)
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
	u.stat2 = value("0")
	u.stat3 = value("—")

	dot := container.NewCenter(container.NewGridWrap(fyne.NewSize(10, 10), u.statusDot))
	tile := func(label string, v fyne.CanvasObject) fyne.CanvasObject {
		return u.card(container.New(layout.NewCustomPaddedVBoxLayout(-10), subtle(label), v))
	}
	status := tile("Status", container.NewHBox(dot, u.statusText))
	if u.server {
		u.stat2.SetText("—")
		u.link = widget.NewHyperlink("Not running", nil)
		u.link.TextStyle.Bold = true
		u.link.SizeName = theme.SizeNameSubHeadingText
		return container.NewGridWithColumns(3, status, tile("Replays available", u.stat2), tile("Web page address", u.link))
	}
	return container.NewGridWithColumns(3, status, tile("Copied this session", u.stat2), tile("Last copy", u.stat3))
}

// card is a rounded panel that groups part of the window.
func (u *ui) card(content fyne.CanvasObject) fyne.CanvasObject {
	bg := canvas.NewRectangle(cardColor(u.app.Settings().ThemeVariant()))
	bg.CornerRadius = 12
	bg.StrokeColor = cardStroke(u.app.Settings().ThemeVariant())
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
	u.cfg.Dest = strings.TrimSpace(u.dest.Text)
	u.cfg.AutoStart = u.auto.Checked
	u.cfg.StartInTray = u.tray.Checked
	if u.server {
		if p, err := parsePort(strings.TrimSpace(u.port.Text)); err == nil {
			u.cfg.WebPort = p
		}
		u.cfg.TSHTheme = strings.TrimSpace(u.theme.Text)
		return
	}
	u.cfg.Station = sanitizeStation(u.station.Text)
	u.cfg.Source = strings.TrimSpace(u.source.Text)
	u.cfg.CopyExisting = u.existing.Checked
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
	if u.server {
		if c.Dest == "" {
			return fmt.Errorf("choose the folder the stations copy replays to")
		}
		if _, err := parsePort(strings.TrimSpace(u.port.Text)); err != nil {
			return fmt.Errorf("port: %v", err)
		}
		return nil
	}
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
	if u.running {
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
	ds := []fyne.Disableable{u.dest, u.destBrowse}
	if u.server {
		ds = append(ds, u.port, u.theme, u.themeBrowse)
	} else {
		ds = append(ds, u.station, u.source, u.sourceBrowse, u.existing)
	}
	for _, d := range ds {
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

func (u *ui) setRunning(on bool) {
	u.running = on
	u.startStop.SetText(u.verb(on))
	if on {
		u.startStop.SetIcon(theme.MediaStopIcon())
		u.startStop.Importance = widget.WarningImportance
		status := "Watching"
		if u.server {
			status = "Online"
		}
		u.setStatus(status, theme.Color(theme.ColorNameSuccess))
	} else {
		u.startStop.SetIcon(theme.MediaPlayIcon())
		u.startStop.Importance = widget.HighImportance
		u.setStatus("Stopped", theme.Color(theme.ColorNameDisabled))
	}
	u.startStop.Enable()
	u.startStop.Refresh()
	u.setFormEnabled(!on)
	if u.desk != nil {
		u.trayToggle.Label = u.verb(on)
		u.trayToggle.Disabled = false
		if u.trayOpenPage != nil {
			u.trayOpenPage.Disabled = !on
		}
		u.trayMenu.Refresh()
		if on {
			u.desk.SetSystemTrayIcon(iconActive)
		} else {
			u.desk.SetSystemTrayIcon(iconIdle)
		}
	}
}

func (u *ui) start() {
	if u.server {
		u.startServer()
	} else {
		u.startWatching()
	}
}

func (u *ui) startWatching() {
	opts := u.options()
	ctx, cancel := context.WithCancel(context.Background())
	u.cancel, u.done = cancel, make(chan struct{})
	u.setRunning(true)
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
			u.stat2.SetText(fmt.Sprint(u.copied))
			u.stat3.SetText(time.Now().Format("15:04:05"))
		})
	}
	done := u.done
	go func() {
		defer close(done)
		w.Run(ctx)
	}()
}

func (u *ui) startServer() {
	dir, port := u.cfg.Dest, u.cfg.WebPort
	if err := os.MkdirAll(dir, 0o755); err != nil {
		u.log(logErr, "Cannot reach replays folder %s: %v (the page will say so until it is back)", dir, err)
	}
	themeDir := u.cfg.TSHTheme
	if themeDir == "" {
		themeDir = defaultThemeDir()
		if err := ensureThemeDir(themeDir); err != nil {
			u.log(logErr, "Could not create theme folder %s: %v", themeDir, err)
		}
	}

	ws := NewWebServer(dir, themeDir)
	ws.CORSOrigins = u.cfg.CORSOrigins
	ws.OnDownload = func(file, remote string) {
		fyne.Do(func() { u.log(logOK, "Downloaded %s by %s", file, remote) })
	}
	if err := ws.Start(port); err != nil {
		u.log(logErr, "Could not start the web page on port %d: %v", port, err)
		u.show()
		dialog.ShowError(fmt.Errorf("could not start the web page on port %d.\nIs another program using that port? Try a different one.\n\n%v", port, err), u.win)
		return
	}
	u.web = ws
	u.setRunning(true)

	addrs := pageAddresses(port)
	u.link.SetText(strings.TrimPrefix(addrs[0], "http://"))
	if p, err := url.Parse(addrs[0]); err == nil {
		u.link.SetURL(p)
	}
	u.log(logOK, "Replay page is online at %s", strings.Join(addrs, "  or  "))
	u.log(logInfo, "Serving replays from %s", dir)
	if len(u.cfg.CORSOrigins) > 0 {
		u.log(logInfo, "Other sites allowed to use the replay list (CORS): %s", strings.Join(u.cfg.CORSOrigins, ", "))
	}
	if layout := ws.layout(); layout != "" {
		msg := "Using TSH theme from " + layout
		if ev := tshEventName(layout); ev != "" {
			msg += " (" + ev + ")"
		}
		u.log(logInfo, "%s", msg)
	} else {
		u.log(logInfo, "No TSH theme yet: drop your TSH layout files into %s to theme the page", themeDir)
	}

	// Keep the "Replays available" tile current.
	ctx, cancel := context.WithCancel(context.Background())
	u.cancel, u.done = cancel, make(chan struct{})
	done := u.done
	go func() {
		defer close(done)
		t := time.NewTicker(10 * time.Second)
		defer t.Stop()
		for {
			n := "—"
			if list, err := ws.Replays(); err == nil {
				n = strconv.Itoa(len(list))
			}
			fyne.Do(func() { u.stat2.SetText(n) })
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}

func (u *ui) stop() {
	cancel, done, ws := u.cancel, u.done, u.web
	u.cancel, u.done, u.web = nil, nil, nil
	if cancel != nil {
		cancel()
	}
	u.startStop.Disable()
	if u.trayToggle != nil {
		u.trayToggle.Disabled = true
		u.trayMenu.Refresh()
	}
	u.setStatus("Stopping…", theme.Color(theme.ColorNameWarning))
	go func() {
		if done != nil {
			<-done // let an in-progress copy finish before allowing a restart
		}
		if ws != nil {
			ws.Stop()
		}
		fyne.Do(func() {
			u.log(logInfo, "Stopped")
			if u.link != nil {
				u.link.SetText("Not running")
				u.link.SetURL(nil)
			}
			u.setRunning(false)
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
