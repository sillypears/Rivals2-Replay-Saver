package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFirstRunCreatesConfigNextToProgram(t *testing.T) {
	appDir, userDir := t.TempDir(), t.TempDir()
	next := filepath.Join(appDir, "config.ini")
	user := filepath.Join(userDir, "Rivals2ReplaySaver", "config.ini")

	cfg, err := loadConfigFrom([]string{next, user})
	if err != nil || !cfg.created || cfg.path != next {
		t.Fatalf("got path=%q created=%v err=%v; want %q created", cfg.path, cfg.created, err, next)
	}
	data, err := os.ReadFile(next)
	if err != nil || !strings.Contains(string(data), "copy_to =") {
		t.Fatalf("config.ini not written: %v\n%s", err, data)
	}

	// Second run reads the file instead of creating another.
	cfg, err = loadConfigFrom([]string{next, user})
	if err != nil || cfg.created || cfg.path != next {
		t.Fatalf("second run: path=%q created=%v err=%v", cfg.path, cfg.created, err)
	}
	if _, err := os.Stat(user); err == nil {
		t.Error("should not also create the per-user file")
	}
}

func TestFirstRunFallsBackWhenProgramFolderIsReadOnly(t *testing.T) {
	// A path under a regular file can never be created, like a locked folder.
	blocker := filepath.Join(t.TempDir(), "file")
	os.WriteFile(blocker, nil, 0o644)
	user := filepath.Join(t.TempDir(), "Rivals2ReplaySaver", "config.ini")

	cfg, err := loadConfigFrom([]string{filepath.Join(blocker, "config.ini"), user})
	if err != nil || !cfg.created || cfg.path != user {
		t.Fatalf("got path=%q created=%v err=%v; want %q", cfg.path, cfg.created, err, user)
	}
}

func TestIsGoRunBuild(t *testing.T) {
	for exe, want := range map[string]bool{
		"/tmp/go-build3471/b001/exe/rivals2-replay-saver":                     true,
		`C:\Users\me\AppData\Local\Temp\go-build123\b001\exe\app.exe`:         true,
		`C:\Tools\ReplaySaver\rivals2-replay-saver-windows-amd64.exe`:         false,
		"/home/me/rivals2-replay-saver/dist/rivals2-replay-saver-linux-amd64": false,
	} {
		if got := isGoRunBuild(exe); got != want {
			t.Errorf("isGoRunBuild(%q) = %v, want %v", exe, got, want)
		}
	}
}

func TestParseINI(t *testing.T) {
	t.Setenv("REPLAY_SHARE", `\\nas\replays`)
	cfg := defaultConfig()
	src := `
; comment
[settings]
station =
copy_to = "%REPLAY_SHARE%\event"
copy_existing = TRUE
auto_start = 0
cors_origins = https://sandberts.space, https://example.org
`
	if err := parseINI([]byte(src), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Station != defaultStation() {
		t.Errorf("blank station should fall back to host name, got %q", cfg.Station)
	}
	if cfg.Source != defaultSource() {
		t.Errorf("missing replay_folder should use the default, got %q", cfg.Source)
	}
	if cfg.Dest != `\\nas\replays\event` {
		t.Errorf("copy_to = %q", cfg.Dest)
	}
	if len(cfg.CORSOrigins) != 2 || cfg.CORSOrigins[1] != "https://example.org" {
		t.Errorf("cors_origins = %q", cfg.CORSOrigins)
	}
	if !cfg.CopyExisting || cfg.AutoStart {
		t.Errorf("bools parsed wrong: %+v", cfg)
	}
}

func TestParseINIInlineComments(t *testing.T) {
	cfg := defaultConfig()
	src := "station =   ; blank = host name\ncopy_to = D:\\replays#1;x   # the share\nauto_start = false ; off\n"
	if err := parseINI([]byte(src), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Station != defaultStation() || cfg.Dest != `D:\replays#1;x` || cfg.AutoStart {
		t.Errorf("got station=%q dest=%q auto=%v", cfg.Station, cfg.Dest, cfg.AutoStart)
	}
}

func TestParseINIReportsMistakes(t *testing.T) {
	cfg := defaultConfig()
	err := parseINI([]byte("auto_start = maybe\ncopyto = x\nnonsense\n"), &cfg)
	if err == nil || !strings.Contains(err.Error(), "line 1") || !strings.Contains(err.Error(), "line 2") || !strings.Contains(err.Error(), "line 3") {
		t.Fatalf("want errors for lines 1-3, got %v", err)
	}
}

func TestINIRoundTripKeepsAutomaticValuesBlank(t *testing.T) {
	cfg := defaultConfig()
	cfg.Dest = `Z:\replays`
	cfg.CopyExisting = true
	out := string(formatINI(cfg))
	if !strings.Contains(out, "\nstation = \n") || !strings.Contains(out, "\nreplay_folder = \n") {
		t.Errorf("host name / default folder should be saved blank:\n%s", out)
	}
	back := defaultConfig()
	if err := parseINI([]byte(out), &back); err != nil {
		t.Fatal(err)
	}
	if back.Dest != cfg.Dest || back.CopyExisting != cfg.CopyExisting || back.Station != cfg.Station {
		t.Errorf("round trip mismatch: %+v vs %+v", back, cfg)
	}
}

func TestParseINITimings(t *testing.T) {
	cfg := defaultConfig()
	if cfg.PollInterval != DefaultPollInterval || cfg.SettleTime != DefaultSettleTime {
		t.Fatalf("defaults not applied: %v %v", cfg.PollInterval, cfg.SettleTime)
	}
	if err := parseINI([]byte("poll_interval = 0.5\nsettle_time = 10s ; slow share\n"), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.PollInterval != 500*time.Millisecond || cfg.SettleTime != 10*time.Second {
		t.Errorf("got poll=%v settle=%v", cfg.PollInterval, cfg.SettleTime)
	}
	if err := parseINI([]byte("poll_interval =\nsettle_time =\n"), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.PollInterval != DefaultPollInterval || cfg.SettleTime != DefaultSettleTime {
		t.Errorf("blank should mean default, got poll=%v settle=%v", cfg.PollInterval, cfg.SettleTime)
	}
	err := parseINI([]byte("poll_interval = 0\nsettle_time = soon\npoll_interval = 3600\n"), &cfg)
	if err == nil || !strings.Contains(err.Error(), "line 1") || !strings.Contains(err.Error(), "line 2") || !strings.Contains(err.Error(), "line 3") {
		t.Errorf("want errors for lines 1-3, got %v", err)
	}
}

func TestINIRoundTripTimings(t *testing.T) {
	cfg := defaultConfig()
	out := string(formatINI(cfg))
	if !strings.Contains(out, "\npoll_interval = \n") || !strings.Contains(out, "\nsettle_time = \n") {
		t.Errorf("default timings should be saved blank:\n%s", out)
	}
	cfg.PollInterval, cfg.SettleTime = 1500*time.Millisecond, 8*time.Second
	back := defaultConfig()
	if err := parseINI(formatINI(cfg), &back); err != nil {
		t.Fatal(err)
	}
	if back.PollInterval != cfg.PollInterval || back.SettleTime != cfg.SettleTime {
		t.Errorf("round trip: got %v %v", back.PollInterval, back.SettleTime)
	}
}
