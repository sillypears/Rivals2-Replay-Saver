package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed web/index.html
var indexHTML []byte

// Replay is one file shown on the web page.
type Replay struct {
	Station string    `json:"station"`
	File    string    `json:"file"`
	URL     string    `json:"url"`
	Played  time.Time `json:"played"` // from the file name, else the file's modified time
	Size    int64     `json:"size"`
	Players []Player  `json:"players"`
	Game    int       `json:"game"`
}

type Player struct {
	Name      string `json:"name"`
	Character string `json:"character"`
}

// The game names replays like
// 2026-12-08_11-14-10-375-pears(Lox)-Ethren(Oly)-Game1.rpl
var (
	replayNameRe = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2}_\d{2}-\d{2}-\d{2})-(\d{1,3})-(.*)-Game(\d+)\.rpl$`)
	playerRe     = regexp.MustCompile(`(.+?)\(([^()]*)\)(?:-|$)`)
)

func parseReplayName(name string) (played time.Time, players []Player, game int, ok bool) {
	m := replayNameRe.FindStringSubmatch(name)
	if m == nil {
		return
	}
	t, err := time.ParseInLocation("2006-01-02_15-04-05", m[1], time.Local)
	if err != nil {
		return
	}
	ms, _ := strconv.Atoi(m[2])
	played = t.Add(time.Duration(ms) * time.Millisecond)
	for _, p := range playerRe.FindAllStringSubmatch(m[3], -1) {
		players = append(players, Player{Name: p[1], Character: p[2]})
	}
	game, _ = strconv.Atoi(m[4])
	return played, players, game, true
}

// listReplays finds the replays in root: one folder per station, plus any
// replays sitting directly in root. Newest first.
func listReplays(root string) ([]Replay, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var out []Replay
	add := func(station, dir string, files []os.DirEntry) {
		for _, f := range files {
			if !f.Type().IsRegular() || !strings.EqualFold(filepath.Ext(f.Name()), ReplayExt) {
				continue
			}
			info, err := f.Info()
			if err != nil {
				continue
			}
			r := Replay{Station: station, File: f.Name(), Size: info.Size(), Played: info.ModTime()}
			if played, players, game, ok := parseReplayName(f.Name()); ok {
				r.Played, r.Players, r.Game = played, players, game
			}
			r.URL = "/files/" + url.PathEscape(f.Name())
			if station != "" {
				r.URL = "/files/" + url.PathEscape(station) + "/" + url.PathEscape(f.Name())
			}
			out = append(out, r)
		}
	}
	add("", root, entries)
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		files, err := os.ReadDir(filepath.Join(root, e.Name()))
		if err != nil {
			continue
		}
		add(e.Name(), filepath.Join(root, e.Name()), files)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Played.After(out[j].Played) })
	return out, nil
}

// WebServer serves the replay page and the replay files, read-only.
type WebServer struct {
	dir      string
	themeDir string // where TSH theme files are dropped
	srv      *http.Server
	ln       net.Listener

	// OnDownload, if set, is called for each replay downloaded.
	OnDownload func(file, remote string)

	// CORSOrigins are the other websites allowed to fetch the replay list and
	// files from a browser, e.g. "https://sandberts.space". "*" allows any.
	CORSOrigins []string

	mu     sync.Mutex
	cached []Replay
	when   time.Time
}

// NewWebServer serves the replays in dir, themed by the TSH files in themeDir
// if there are any.
func NewWebServer(dir, themeDir string) *WebServer { return &WebServer{dir: dir, themeDir: themeDir} }

// layout finds the TSH layout on every request, so dropped-in or changed
// theme files are picked up without a restart. "" means the built-in look.
func (s *WebServer) layout() string {
	l, err := findTSHLayout(s.themeDir)
	if err != nil {
		return ""
	}
	return l
}

// Start listens on port on every network interface.
func (s *WebServer) Start(port int) error {
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		return err
	}
	s.ln = ln
	s.srv = &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go s.srv.Serve(ln)
	return nil
}

func (s *WebServer) Stop() {
	if s.srv == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	s.srv.Shutdown(ctx)
}

func (s *WebServer) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'unsafe-inline'")
		w.Write(indexHTML)
	})
	mux.HandleFunc("GET /favicon.svg", serveIcon)
	mux.HandleFunc("GET /favicon.ico", serveIcon) // browsers that ignore the <link>
	mux.HandleFunc("GET /api/replays", s.serveList)
	mux.HandleFunc("GET /files/", s.serveFile)
	mux.HandleFunc("GET /theme.css", s.serveThemeCSS)
	mux.HandleFunc("GET /theme/", s.serveThemeAsset)
	return s.cors(mux)
}

// serveIcon serves the app icon (an SVG) as the page's favicon.
func serveIcon(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "max-age=86400")
	w.Write(iconActiveSVG)
}

func (s *WebServer) allowedOrigin(origin string) bool {
	origin = strings.TrimSuffix(origin, "/")
	for _, o := range s.CORSOrigins {
		if o == "*" || strings.EqualFold(strings.TrimSuffix(o, "/"), origin) {
			return true
		}
	}
	return false
}

// cors lets the allowed websites read responses, and answers their preflight
// requests, including Chrome's check before a public site may reach a
// private-network address like this server.
func (s *WebServer) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Add("Vary", "Origin")
		origin := r.Header.Get("Origin")
		if origin == "" || !s.allowedOrigin(origin) {
			next.ServeHTTP(w, r)
			return
		}
		h.Set("Access-Control-Allow-Origin", origin)
		h.Set("Access-Control-Expose-Headers", "Content-Disposition, Content-Length, Content-Range, Accept-Ranges")
		if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
			h.Set("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
			h.Set("Access-Control-Allow-Headers", "Range")
			h.Set("Access-Control-Max-Age", "600")
			if r.Header.Get("Access-Control-Request-Private-Network") == "true" {
				h.Set("Access-Control-Allow-Private-Network", "true")
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Replays lists the folder, reusing a listing up to two seconds old so many
// open pages do not each walk a network share.
func (s *WebServer) Replays() ([]Replay, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cached != nil && time.Since(s.when) < 2*time.Second {
		return s.cached, nil
	}
	list, err := listReplays(s.dir)
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []Replay{}
	}
	s.cached, s.when = list, time.Now()
	return list, nil
}

func (s *WebServer) serveList(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	list, err := s.Replays()
	resp := struct {
		Replays []Replay `json:"replays"`
		Error   string   `json:"error,omitempty"`
		Themed  bool     `json:"themed"`
		Event   string   `json:"event,omitempty"`
		Logo    bool     `json:"logo"`
	}{Replays: list}
	if layout := s.layout(); layout != "" {
		resp.Themed = true
		resp.Event = tshEventName(layout)
		_, err := os.Stat(filepath.Join(layout, "logo.png"))
		resp.Logo = err == nil
	}
	if err != nil {
		resp.Replays = []Replay{}
		resp.Error = "The replay folder can't be read right now."
	}
	json.NewEncoder(w).Encode(resp)
}

func (s *WebServer) serveFile(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(r.URL.Path, "/files/")
	parts := strings.Split(rel, "/")
	if len(parts) > 2 || !strings.EqualFold(filepath.Ext(rel), ReplayExt) {
		http.NotFound(w, r)
		return
	}
	for _, p := range parts {
		if p == "" || p == "." || p == ".." || strings.ContainsAny(p, `\:`) {
			http.NotFound(w, r)
			return
		}
	}
	// os.Root refuses anything that would leave the folder, symlinks included.
	root, err := os.OpenRoot(s.dir)
	if err != nil {
		http.Error(w, "replay folder unavailable", http.StatusServiceUnavailable)
		return
	}
	defer root.Close()
	f, err := root.Open(filepath.FromSlash(rel))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			http.NotFound(w, r)
		} else {
			http.Error(w, "cannot open replay", http.StatusForbidden)
		}
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	name := parts[len(parts)-1]
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	http.ServeContent(w, r, name, info.ModTime(), f)
	if s.OnDownload != nil && r.Header.Get("Range") == "" {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		s.OnDownload(rel, host)
	}
}

func (s *WebServer) serveThemeCSS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	layout := s.layout()
	if layout == "" {
		return
	}
	css, err := themeCSS(layout)
	if err != nil {
		return // fall back to the built-in look
	}
	w.Write(css)
}

// themeAssetTypes are the only layout files served: fonts and images.
var themeAssetTypes = map[string]bool{
	".ttf": true, ".otf": true, ".woff": true, ".woff2": true,
	".png": true, ".jpg": true, ".jpeg": true, ".webp": true, ".gif": true, ".svg": true,
}

func (s *WebServer) serveThemeAsset(w http.ResponseWriter, r *http.Request) {
	layout := s.layout()
	rel, ok := layoutRelPath(strings.TrimPrefix(r.URL.Path, "/theme/"))
	if layout == "" || !ok || !themeAssetTypes[strings.ToLower(path.Ext(rel))] {
		http.NotFound(w, r)
		return
	}
	root, err := os.OpenRoot(layout)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer root.Close()
	f, err := root.Open(filepath.FromSlash(rel))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	if strings.EqualFold(path.Ext(rel), ".svg") {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	}
	http.ServeContent(w, r, rel, info.ModTime(), f)
}

// pageAddresses lists the URLs other devices on the network can use.
func pageAddresses(port int) []string {
	var out []string
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		ipn, ok := a.(*net.IPNet)
		if !ok || ipn.IP.To4() == nil || ipn.IP.IsLoopback() || ipn.IP.IsLinkLocalUnicast() {
			continue
		}
		u := fmt.Sprintf("http://%s:%d", ipn.IP, port)
		if ipn.IP.IsPrivate() {
			out = append([]string{u}, out...)
		} else {
			out = append(out, u)
		}
	}
	if h := defaultStation(); h != "" {
		out = append(out, fmt.Sprintf("http://%s:%d", h, port))
	}
	if len(out) == 0 {
		out = append(out, fmt.Sprintf("http://localhost:%d", port))
	}
	return out
}
