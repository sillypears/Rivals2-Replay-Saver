package main

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	appDirName     = "Rivals2ReplaySaver"
	configFileName = "config.ini"
	defaultWebPort = 8080
)

// Config holds the settings shown in the window.

type Config struct {
	Station      string
	Source       string
	Dest         string
	CopyExisting bool
	AutoStart    bool
	StartInTray  bool
	WebServer    bool
	WebPort      int
	TSHTheme     string
	CORSOrigins  []string
	PollInterval time.Duration
	SettleTime   time.Duration

	path    string
	created bool
}

func defaultConfig() Config {
	return Config{
		Station:      defaultStation(),
		Source:       defaultSource(),
		CopyExisting: false,
		AutoStart:    true,
		StartInTray:  false,
		WebServer:    false,
		WebPort:      defaultWebPort,
		CORSOrigins:  []string{"https://sandberts.space"},
		PollInterval: DefaultPollInterval,
		SettleTime:   DefaultSettleTime,
	}
}

func configPaths() []string {
	var out []string
	if dir := programDir(); dir != "" {
		out = append(out, filepath.Join(dir, configFileName))
	}
	if dir, err := os.UserConfigDir(); err == nil {
		out = append(out, filepath.Join(dir, appDirName, configFileName))
	}
	return out
}

func programDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	if isGoRunBuild(exe) {
		if wd, err := os.Getwd(); err == nil {
			return wd
		}
	}
	return filepath.Dir(exe)
}

func isGoRunBuild(exe string) bool {
	for _, part := range strings.FieldsFunc(exe, func(r rune) bool { return r == '/' || r == '\\' }) {
		if strings.HasPrefix(part, "go-build") {
			return true
		}
	}
	return false
}

func loadConfig() (Config, error) { return loadConfigFrom(configPaths()) }

func loadConfigFrom(paths []string) (Config, error) {
	cfg := defaultConfig()
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		cfg.path = p
		return cfg, parseINI(data, &cfg)
	}
	var errs []string
	for _, p := range paths {
		cfg.path = p
		err := saveConfig(cfg)
		if err == nil {
			cfg.created = true
			return cfg, nil
		}
		errs = append(errs, err.Error())
	}
	return cfg, fmt.Errorf("could not create a settings file: %s", strings.Join(errs, "; "))
}

func saveConfig(cfg Config) error {
	if cfg.path == "" {
		return fmt.Errorf("no settings location available")
	}
	if err := os.MkdirAll(filepath.Dir(cfg.path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(cfg.path, formatINI(cfg), 0o644)
}

func parseINI(data []byte, cfg *Config) error {
	var bad []string
	sc := bufio.NewScanner(bytes.NewReader(data))
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' || line[0] == ';' || line[0] == '[' {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			bad = append(bad, fmt.Sprintf("line %d: expected key = value", n))
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		val = strings.TrimSpace(stripInlineComment(val))
		if len(val) >= 2 && (val[0] == '"' && val[len(val)-1] == '"' || val[0] == '\'' && val[len(val)-1] == '\'') {
			val = val[1 : len(val)-1]
		}

		var err error
		switch key {
		case "station":
			if s := sanitizeStation(expandEnv(val)); s != "" {
				cfg.Station = s
			}
		case "replay_folder":
			if val != "" {
				cfg.Source = expandEnv(val)
			}
		case "copy_to":
			cfg.Dest = expandEnv(val)
		case "copy_existing":
			cfg.CopyExisting, err = parseBool(val)
		case "auto_start":
			cfg.AutoStart, err = parseBool(val)
		case "start_in_tray":
			cfg.StartInTray, err = parseBool(val)
		case "web_server":
			cfg.WebServer, err = parseBool(val)
		case "web_port":
			cfg.WebPort, err = parsePort(val)
		case "tsh_theme":
			cfg.TSHTheme = expandEnv(val)
		case "cors_origins":
			cfg.CORSOrigins = splitList(val)
		case "poll_interval":
			cfg.PollInterval, err = parseSeconds(val, DefaultPollInterval, 250*time.Millisecond, 10*time.Minute)
		case "settle_time":
			cfg.SettleTime, err = parseSeconds(val, DefaultSettleTime, time.Second, 30*time.Minute)
		default:
			err = fmt.Errorf("unknown setting %q", key)
		}
		if err != nil {
			bad = append(bad, fmt.Sprintf("line %d: %v", n, err))
		}
	}
	if len(bad) > 0 {
		return fmt.Errorf("%s", strings.Join(bad, "; "))
	}
	return nil
}

func stripInlineComment(s string) string {
	for i := 0; i < len(s); i++ {
		if (s[i] == ';' || s[i] == '#') && (i == 0 || s[i-1] == ' ' || s[i-1] == '\t') {
			return s[:i]
		}
	}
	return s
}

// splitList splits "a, b c" into [a b c].
func splitList(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' })
}

func parsePort(s string) (int, error) {
	if s == "" {
		return defaultWebPort, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > 65535 {
		return 0, fmt.Errorf("%q is not a port number (1-65535)", s)
	}
	return n, nil
}

// parseSeconds reads a number of seconds such as "2", "0.5" or "2s".
// Blank means def; values outside min..max are refused.
func parseSeconds(s string, def, min, max time.Duration) (time.Duration, error) {
	if s == "" {
		return def, nil
	}
	f, err := strconv.ParseFloat(strings.TrimSuffix(strings.ToLower(s), "s"), 64)
	d := time.Duration(f * float64(time.Second))
	if err != nil || d < min || d > max {
		return 0, fmt.Errorf("%q is not a number of seconds between %s and %s", s, seconds(min), seconds(max))
	}
	return d, nil
}

// seconds formats d the way parseSeconds reads it: 2, 0.5, 60.
func seconds(d time.Duration) string {
	return strconv.FormatFloat(d.Seconds(), 'f', -1, 64)
}

func parseBool(s string) (bool, error) {
	switch strings.ToLower(s) {
	case "true", "yes", "on", "1":
		return true, nil
	case "false", "no", "off", "0":
		return false, nil
	}
	return false, fmt.Errorf("%q is not true or false", s)
}

var envVar = regexp.MustCompile(`%([A-Za-z_][A-Za-z0-9_]*)%`)

// expandEnv replaces %NAME% with the environment variable NAME, on any OS.
func expandEnv(s string) string {
	return envVar.ReplaceAllStringFunc(s, func(m string) string {
		if v, ok := os.LookupEnv(m[1 : len(m)-1]); ok {
			return v
		}
		return m
	})
}

func formatINI(cfg Config) []byte {
	station := cfg.Station
	if station == defaultStation() {
		station = ""
	}
	source := cfg.Source
	if filepath.Clean(source) == filepath.Clean(defaultSource()) {
		source = ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, `; Rivals 2 Replay Saver settings.
;
; Put this file next to the program to use the same settings on every
; station. %%NAME%% is replaced with environment variable NAME.

; Name of this station. Its replays are copied into a folder with this
; name inside copy_to. Blank = this computer's host name.
station = %s

; Folder Rivals 2 saves replays in. Blank = the game's default folder.
replay_folder = %s

; Where replays are copied to, e.g. \\nas\replays or Z:\replays.
; Replays land in copy_to\<station>\ with their original file names.
; Folders are created if they do not exist.
copy_to = %s

; Also copy replays that were already in the folder when watching starts.
copy_existing = %t

; Start watching as soon as the program opens.
auto_start = %t

; Open hidden in the system tray instead of showing the window.
; Ignored (the window is shown) if the settings are incomplete.
start_in_tray = %t

; Turn this machine into the replay web server instead of a station: it
; does NOT copy replays, it serves a page listing every replay in copy_to,
; with downloads, at http://<this computer>:<web_port>. Leave this false on
; stations; turn it on for one central machine (or start the program there
; with --server).
web_server = %t
web_port = %d

; TournamentStreamHelper theme for the web page. Blank = the tsh-theme folder
; next to the program: drop your TSH layout files there.
tsh_theme = %s

; Other websites allowed to read the replay list and files from their own
; pages (CORS), separated by commas. * = any website. Blank = none.
cors_origins = %s

; Advanced: how often (in seconds) the replay folder is checked for new
; replays, and how long a replay must stop changing before it is copied.
; Blank = the defaults (%s and %s).
poll_interval = %s
settle_time = %s
`, station, source, cfg.Dest, cfg.CopyExisting, cfg.AutoStart, cfg.StartInTray, cfg.WebServer, cfg.WebPort, cfg.TSHTheme, strings.Join(cfg.CORSOrigins, ", "),
		seconds(DefaultPollInterval), seconds(DefaultSettleTime), defaultSeconds(cfg.PollInterval, DefaultPollInterval), defaultSeconds(cfg.SettleTime, DefaultSettleTime))
	return []byte(b.String())
}

// defaultSeconds writes d, or blank if it is the default, so files keep
// following the program's defaults unless someone changed them on purpose.
func defaultSeconds(d, def time.Duration) string {
	if d == def || d <= 0 {
		return ""
	}
	return seconds(d)
}

func defaultStation() string {
	h, err := os.Hostname()
	if err != nil {
		return "station"
	}
	if i := strings.IndexByte(h, '.'); i > 0 {
		h = h[:i]
	}
	return sanitizeStation(h)
}

func sanitizeStation(s string) string {
	s = strings.TrimSpace(s)
	return strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return -1
		}
		return r
	}, s)
}

func defaultSource() string {
	const rel = "Rivals2/Saved/Replays"
	if runtime.GOOS == "windows" {
		local := os.Getenv("LOCALAPPDATA")
		if local == "" {
			if home, err := os.UserHomeDir(); err == nil {
				local = filepath.Join(home, "AppData", "Local")
			}
		}
		return filepath.Join(local, filepath.FromSlash(rel))
	}

	home, _ := os.UserHomeDir()
	prefix := "steamapps/compatdata/2217000/pfx/drive_c/users/steamuser/AppData/Local/" + rel
	candidates := []string{
		filepath.Join(home, ".local/share/Steam", prefix),
		filepath.Join(home, ".steam/steam", prefix),
		filepath.Join(home, ".var/app/com.valvesoftware.Steam/.local/share/Steam", prefix),
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && info.IsDir() {
			return c
		}
	}
	return candidates[0]
}
