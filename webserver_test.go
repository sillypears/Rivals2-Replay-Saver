package main

import (
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseReplayName(t *testing.T) {
	played, players, game, ok := parseReplayName("2026-12-08_11-14-10-375-pears(Lox)-Ethren(Oly)-Game1.rpl")
	if !ok || game != 1 || len(players) != 2 ||
		players[0] != (Player{"pears", "Lox"}) || players[1] != (Player{"Ethren", "Oly"}) {
		t.Fatalf("got %v %v %v", players, game, ok)
	}
	if want := time.Date(2026, 12, 8, 11, 14, 10, 375e6, time.Local); !played.Equal(want) {
		t.Errorf("played = %v, want %v", played, want)
	}

	_, players, game, ok = parseReplayName("2026-12-08_20-50-08-460-Player1(Lox)-Player2(Rog)-Player3(Lox)-Game0.rpl")
	if !ok || game != 0 || len(players) != 3 || players[2].Name != "Player3" {
		t.Errorf("three players: %v %v %v", players, game, ok)
	}
	_, players, _, ok = parseReplayName("2026-12-08_16-36-14-38-Cool-Guy(Bur)-1ceman(Bur)-Game1.rpl")
	if !ok || players[0].Name != "Cool-Guy" || players[1].Name != "1ceman" {
		t.Errorf("dash in tag: %v %v", players, ok)
	}
	if _, _, _, ok := parseReplayName("my replay.rpl"); ok {
		t.Error("unexpected parse of a free-form name")
	}
}

// webFixture is a replays folder with two stations and a TSH drop-in folder.
func webFixture(t *testing.T) (root, themeDir string, srv *httptest.Server) {
	t.Helper()
	base := t.TempDir()
	root = filepath.Join(base, "replays")
	themeDir = filepath.Join(base, "tsh-theme")
	write := func(p, body string) {
		t.Helper()
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, "station1", "2026-12-08_11-14-10-375-pears(Lox)-Ethren(Oly)-Game1.rpl"), "s1g1")
	write(filepath.Join(root, "station2", "2026-12-08_12-00-00-000-Player1(Zet)-Player2(Cla)-Game2.rpl"), "s2g2")
	write(filepath.Join(root, "station2", "2026-12-08_12-30-00-000-a(Lox)-b(Lox)-Game1.rpl.partial"), "half")
	write(filepath.Join(root, "station2", "notes.txt"), "not a replay")
	write(filepath.Join(base, "secret.rpl"), "outside the folder")
	ensureThemeDir(themeDir)

	srv = httptest.NewServer(NewWebServer(root, themeDir).Handler())
	t.Cleanup(srv.Close)
	return root, themeDir, srv
}

func get(t *testing.T, url string) (int, http.Header, string) {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, res.Header, string(b)
}

type listResp struct {
	Replays []Replay `json:"replays"`
	Themed  bool     `json:"themed"`
	Event   string   `json:"event"`
	Logo    bool     `json:"logo"`
}

func getList(t *testing.T, base string) listResp {
	t.Helper()
	_, _, body := get(t, base+"/api/replays")
	var r listResp
	if err := json.Unmarshal([]byte(body), &r); err != nil {
		t.Fatalf("bad JSON: %v\n%s", err, body)
	}
	return r
}

func TestReplayListAndDownload(t *testing.T) {
	_, _, srv := webFixture(t)

	if code, _, body := get(t, srv.URL+"/"); code != 200 || !strings.Contains(body, "<title>Replays</title>") {
		t.Fatalf("index: %d", code)
	}

	list := getList(t, srv.URL)
	if len(list.Replays) != 2 {
		t.Fatalf("want 2 replays (no .partial, no .txt), got %+v", list.Replays)
	}
	if list.Replays[0].Station != "station2" || list.Replays[1].Station != "station1" {
		t.Errorf("want newest first: %+v", list.Replays)
	}
	if list.Themed {
		t.Error("empty theme folder should not count as themed")
	}

	code, hdr, body := get(t, srv.URL+list.Replays[1].URL)
	if code != 200 || body != "s1g1" {
		t.Fatalf("download: %d %q", code, body)
	}
	if cd := hdr.Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment") || !strings.Contains(cd, "pears(Lox)") {
		t.Errorf("Content-Disposition = %q", cd)
	}
}

func TestDownloadsStayInsideReplaysFolder(t *testing.T) {
	_, _, srv := webFixture(t)
	for _, p := range []string{
		"/files/../secret.rpl",
		"/files/station1/../../secret.rpl",
		"/files/%2e%2e/secret.rpl",
		"/files/station1%2f..%2f..%2fsecret.rpl",
		"/files/..%5csecret.rpl",
		"/files/station2/notes.txt",
		"/files/station2/2026-12-08_12-30-00-000-a(Lox)-b(Lox)-Game1.rpl.partial",
		"/files/a/b/c.rpl",
	} {
		if code, _, body := get(t, srv.URL+p); code == 200 || strings.Contains(body, "outside the folder") {
			t.Errorf("%s: got %d %q, want refusal", p, code, body)
		}
	}
}

const tshMainCSS = `
@font-face {
  font-family: "SairaCondensed";
  src: url("./fonts/Saira/Saira_Condensed-Bold.ttf") format("truetype");
}
@font-face { font-family: "Evil"; src: url("../../secret.ttf"); }
body { -webkit-text-stroke: 4px red; }
.tsh_character { width: 100px; }
:root {
  --font: "SairaCondensed", sans-serif;
  --bg-color: rgb(18, 17, 28);
  --p1-score-bg-color: #e53935;
}
/* :root { --bg-color: #ffffff; } */
`

func TestTSHThemeDropIn(t *testing.T) {
	_, themeDir, srv := webFixture(t)

	// Organizer drops in their whole TSH folder while the server is running.
	tsh := filepath.Join(themeDir, "TournamentStreamHelper")
	os.MkdirAll(filepath.Join(tsh, "layout", "fonts", "Saira"), 0o755)
	os.MkdirAll(filepath.Join(tsh, "out"), 0o755)
	os.WriteFile(filepath.Join(tsh, "layout", "main.css"), []byte(tshMainCSS), 0o644)
	os.WriteFile(filepath.Join(tsh, "layout", "fonts", "Saira", "Saira_Condensed-Bold.ttf"), []byte("FONT"), 0o644)
	os.WriteFile(filepath.Join(tsh, "out", "program_state.json"), []byte(`{"tournamentInfo":{"tournamentName":"Rivals Weekly #12"}}`), 0o644)
	list := getList(t, srv.URL)
	if !list.Themed || list.Event != "Rivals Weekly #12" || list.Logo {
		t.Errorf("themed=%v event=%q logo=%v", list.Themed, list.Event, list.Logo)
	}

	_, _, css := get(t, srv.URL+"/theme.css")
	for _, want := range []string{`--bg-color: rgb(18, 17, 28)`, `--p1-score-bg-color: #e53935`, `url("/theme/fonts/Saira/Saira_Condensed-Bold.ttf")`} {
		if !strings.Contains(css, want) {
			t.Errorf("theme.css missing %q:\n%s", want, css)
		}
	}
	for _, bad := range []string{"text-stroke", "tsh_character", "#ffffff", "secret.ttf"} {
		if strings.Contains(css, bad) {
			t.Errorf("theme.css should not contain %q:\n%s", bad, css)
		}
	}

	if code, _, body := get(t, srv.URL+"/theme/fonts/Saira/Saira_Condensed-Bold.ttf"); code != 200 || body != "FONT" {
		t.Errorf("font: %d %q", code, body)
	}
	for _, p := range []string{"/theme/main.css", "/theme/../out/program_state.json", "/theme/%2e%2e/out/program_state.json"} {
		if code, _, _ := get(t, srv.URL+p); code == 200 {
			t.Errorf("%s should not be served", p)
		}
	}
}

func TestDropInFolderPickedUpWithoutRestart(t *testing.T) {
	_, themeDir, srv := webFixture(t)
	if getList(t, srv.URL).Themed {
		t.Fatal("themed before anything was dropped in")
	}
	os.WriteFile(filepath.Join(themeDir, "main.css"), []byte(tshMainCSS), 0o644)
	writePNG(t, filepath.Join(themeDir, "logo.png"), color.NRGBA{0x10, 0x20, 0x80, 0xff}, color.NRGBA{0xff, 0xc0, 0x00, 0xff})
	list := getList(t, srv.URL)
	if !list.Themed || !list.Logo {
		t.Fatalf("dropped-in theme not picked up: %+v", list)
	}
	if code, hdr, _ := get(t, srv.URL+"/theme/logo.png"); code != 200 || hdr.Get("Content-Type") != "image/png" {
		t.Errorf("logo: %d %s", code, hdr.Get("Content-Type"))
	}
}

func TestAutomaticThemeFromLogo(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "main.css"), []byte(tshMainCSS), 0o644)
	os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"automatic_theme": true}`), 0o644)
	// Mostly dark blue with a yellow stripe and some white (ignored).
	writePNG(t, filepath.Join(dir, "logo.png"), color.NRGBA{0x10, 0x20, 0x80, 0xff}, color.NRGBA{0xff, 0xc0, 0x00, 0xff})

	css, err := themeCSS(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := string(css)
	auto := s[strings.LastIndex(s, ":root"):]
	for _, want := range []string{
		"--bg-color: rgb(16, 32, 128)",
		"--text-color: rgb(255, 255, 255)",
		"--p1-score-bg-color: rgb(255, 192, 0)",
		"--p1-score-color: rgb(0, 0, 0)",
	} {
		if !strings.Contains(auto, want) {
			t.Errorf("automatic theme missing %q:\n%s", want, auto)
		}
	}
}

// writePNG draws a logo: 60% main color, 30% accent, 10% white.
func writePNG(t *testing.T, p string, main, accent color.NRGBA) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 100, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 100; x++ {
			c := main
			switch {
			case y >= 90:
				c = color.NRGBA{0xff, 0xff, 0xff, 0xff}
			case y >= 60:
				c = accent
			}
			img.Set(x, y, c)
		}
	}
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	png.Encode(f, img)
}

func TestCORS(t *testing.T) {
	root, themeDir, _ := webFixture(t)
	ws := NewWebServer(root, themeDir)
	ws.CORSOrigins = []string{"https://sandberts.space"}
	srv := httptest.NewServer(ws.Handler())
	defer srv.Close()

	do := func(method, path, origin string, hdr map[string]string) *http.Response {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, nil)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res
	}

	file := "/files/station1/2026-12-08_11-14-10-375-pears%28Lox%29-Ethren%28Oly%29-Game1.rpl"
	for _, p := range []string{"/api/replays", file} {
		res := do("GET", p, "https://sandberts.space", nil)
		if got := res.Header.Get("Access-Control-Allow-Origin"); res.StatusCode != 200 || got != "https://sandberts.space" {
			t.Errorf("%s: status %d, allow-origin %q", p, res.StatusCode, got)
		}
		if res := do("GET", p, "https://evil.example", nil); res.Header.Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("%s: other site was allowed", p)
		}
	}
	if res := do("GET", file, "https://sandberts.space", nil); !strings.Contains(res.Header.Get("Access-Control-Expose-Headers"), "Content-Disposition") {
		t.Error("Content-Disposition not exposed")
	}

	pre := do("OPTIONS", file, "https://sandberts.space", map[string]string{
		"Access-Control-Request-Method":          "GET",
		"Access-Control-Request-Headers":         "range",
		"Access-Control-Request-Private-Network": "true",
	})
	if pre.StatusCode != 204 || pre.Header.Get("Access-Control-Allow-Private-Network") != "true" ||
		!strings.Contains(pre.Header.Get("Access-Control-Allow-Methods"), "GET") {
		t.Errorf("preflight: %d %v", pre.StatusCode, pre.Header)
	}
	if res := do("OPTIONS", file, "https://evil.example", map[string]string{"Access-Control-Request-Method": "GET"}); res.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Error("preflight allowed another site")
	}

	ws.CORSOrigins = []string{"*"}
	if res := do("GET", "/api/replays", "https://anything.example", nil); res.Header.Get("Access-Control-Allow-Origin") != "https://anything.example" {
		t.Error("* should allow any site")
	}
}

func TestFaviconIsSVG(t *testing.T) {
	_, _, srv := webFixture(t)
	code, hdr, body := get(t, srv.URL+"/favicon.svg")
	if code != 200 || hdr.Get("Content-Type") != "image/svg+xml" || !strings.Contains(body, "<svg") {
		t.Fatalf("favicon: %d %s", code, hdr.Get("Content-Type"))
	}
	if _, _, page := get(t, srv.URL+"/"); !strings.Contains(page, `rel="icon" type="image/svg+xml" href="favicon.svg"`) {
		t.Error("page does not link the SVG favicon")
	}
}
