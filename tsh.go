package main

// Theming the replay page with a TournamentStreamHelper (TSH) layout, so the
// page matches the organizer's stream: TSH's main.css defines the colors and
// fonts as CSS variables, logo.png is the organizer's logo, and with
// "automatic_theme" in settings.json the colors come from the logo instead.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// themeDropInName is the folder next to the program where organizers drop
// their TSH files: the whole TSH folder, its layout folder, or just main.css,
// logo.png and fonts/.
const themeDropInName = "tsh-theme"

const themeReadme = `Drop your TournamentStreamHelper (TSH) theme here to style the replay page.

Copy in any of:
  - your whole TSH folder
  - just its "layout" folder
  - or only main.css, logo.png, settings.json and the fonts folder

The page uses the colors and fonts from main.css and shows logo.png. With
"automatic_theme": true in settings.json, the colors come from the logo.
If TSH's "out" folder is here too, the page shows the tournament name.

Changes show up the next time the page is loaded; no restart needed.
`

// defaultThemeDir is the drop-in folder next to the program.
func defaultThemeDir() string {
	dir := programDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, themeDropInName)
}

// ensureThemeDir creates the drop-in folder with instructions, if missing.
func ensureThemeDir(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	readme := filepath.Join(dir, "README.txt")
	if _, err := os.Stat(readme); err == nil {
		return nil
	}
	return os.WriteFile(readme, []byte(strings.ReplaceAll(themeReadme, "\n", "\r\n")), 0o644)
}

// findTSHLayout accepts the TSH folder, its layout folder, or a folder
// holding main.css directly.
func findTSHLayout(dir string) (string, error) {
	if dir == "" {
		return "", fmt.Errorf("no theme folder")
	}
	candidates := []string{dir, filepath.Join(dir, "layout")}
	// Also look one folder down, for a whole TSH folder dropped in as is.
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
				sub := filepath.Join(dir, e.Name())
				candidates = append(candidates, sub, filepath.Join(sub, "layout"))
			}
		}
	}
	for _, d := range candidates {
		if _, err := os.Stat(filepath.Join(d, "main.css")); err == nil {
			return d, nil
		}
	}
	return "", fmt.Errorf("no TSH layout in %s (expected main.css there or in its layout folder)", dir)
}

var (
	cssComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
	cssURL     = regexp.MustCompile(`url\(\s*(['"]?)([^'")]+)(['"]?)\s*\)`)
)

// themeCSS builds a stylesheet holding only the layout's @font-face rules and
// :root variables. The rest of main.css styles stream overlays, not web pages.
// Font URLs are rewritten to /theme/..., which serves the layout folder.
func themeCSS(layout string) ([]byte, error) {
	src, err := os.ReadFile(filepath.Join(layout, "main.css"))
	if err != nil {
		return nil, err
	}
	css := cssComment.ReplaceAllString(string(src), "")

	var out strings.Builder
	for _, block := range cssBlocks(css, "@font-face") {
		out.WriteString(cssURL.ReplaceAllStringFunc(block, func(m string) string {
			u := cssURL.FindStringSubmatch(m)[2]
			if p, ok := layoutRelPath(u); ok {
				return `url("/theme/` + p + `")`
			}
			return `url("about:invalid")`
		}))
		out.WriteString("\n")
	}
	for _, block := range cssBlocks(css, ":root") {
		out.WriteString(block)
		out.WriteString("\n")
	}
	if autoThemeEnabled(layout) {
		if vars, err := logoThemeVars(filepath.Join(layout, "logo.png")); err == nil {
			out.WriteString(vars)
		}
	}
	return []byte(out.String()), nil
}

// cssBlocks returns every "<prefix> { ... }" block at the top level of css.
func cssBlocks(css, prefix string) []string {
	var out []string
	for i := 0; i < len(css); {
		j := strings.Index(css[i:], prefix)
		if j < 0 {
			break
		}
		start := i + j
		k := start + len(prefix)
		for k < len(css) && (css[k] == ' ' || css[k] == '\t' || css[k] == '\n' || css[k] == '\r') {
			k++
		}
		if k >= len(css) || css[k] != '{' {
			i = start + len(prefix)
			continue
		}
		depth, end := 0, -1
		for p := k; p < len(css); p++ {
			if css[p] == '{' {
				depth++
			} else if css[p] == '}' {
				depth--
				if depth == 0 {
					end = p + 1
					break
				}
			}
		}
		if end < 0 {
			break
		}
		out = append(out, css[start:end])
		i = end
	}
	return out
}

// layoutRelPath cleans a relative URL from main.css; ok is false for anything
// that is absolute or would leave the layout folder.
func layoutRelPath(u string) (string, bool) {
	if strings.Contains(u, ":") || strings.HasPrefix(u, "/") || strings.HasPrefix(u, `\`) {
		return "", false
	}
	p := path.Clean(strings.ReplaceAll(u, `\`, "/"))
	if p == "." || p == ".." || strings.HasPrefix(p, "../") {
		return "", false
	}
	return p, true
}

func autoThemeEnabled(layout string) bool {
	data, err := os.ReadFile(filepath.Join(layout, "settings.json"))
	if err != nil {
		return false
	}
	var s struct {
		AutomaticTheme bool `json:"automatic_theme"`
	}
	return json.Unmarshal(data, &s) == nil && s.AutomaticTheme
}

// logoThemeVars mirrors TSH's GetLogoColors: the logo's most common color is
// the background, the next distinct one the accent, each with black or white
// text, whichever contrasts.
func logoThemeVars(logo string) (string, error) {
	f, err := os.Open(logo)
	if err != nil {
		return "", err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return "", err
	}
	pal := dominantColors(img)
	if len(pal) == 0 {
		return "", fmt.Errorf("logo has no opaque colors")
	}
	bg, accent := pal[0], pal[0]
	if len(pal) > 1 {
		accent = pal[1]
	}
	return fmt.Sprintf(`:root {
  --bg-color: %[1]s;
  --text-color: %[2]s;
  --p1-score-bg-color: %[3]s;
  --p2-score-bg-color: %[3]s;
  --p1-sponsor-color: %[3]s;
  --p2-sponsor-color: %[3]s;
  --p1-score-color: %[4]s;
  --p2-score-color: %[4]s;
}
`, bg.css(), bg.contrast().css(), accent.css(), accent.contrast().css()), nil
}

type rgb struct{ r, g, b int }

func (c rgb) css() string { return fmt.Sprintf("rgb(%d, %d, %d)", c.r, c.g, c.b) }

// contrast picks black or white text, using TSH's formula.
func (c rgb) contrast() rgb {
	if (c.r*299+c.g*587+c.b*114)/1000 > 125 {
		return rgb{0, 0, 0}
	}
	return rgb{255, 255, 255}
}

// dominantColors returns up to two well-separated common colors, ignoring
// transparent and near-white pixels as ColorThief does.
func dominantColors(img image.Image) []rgb {
	type bucket struct{ n, r, g, b int }
	buckets := map[int]*bucket{}
	bounds := img.Bounds()
	step := max(1, max(bounds.Dx(), bounds.Dy())/200) // sample big logos
	for y := bounds.Min.Y; y < bounds.Max.Y; y += step {
		for x := bounds.Min.X; x < bounds.Max.X; x += step {
			r16, g16, b16, a16 := img.At(x, y).RGBA()
			if a16 < 0x7d00 {
				continue
			}
			// Un-premultiply so semi-transparent edges keep their color.
			r, g, b := int(r16*0xffff/a16)>>8, int(g16*0xffff/a16)>>8, int(b16*0xffff/a16)>>8
			if r > 250 && g > 250 && b > 250 {
				continue
			}
			key := (r>>4)<<8 | (g>>4)<<4 | b>>4
			bk := buckets[key]
			if bk == nil {
				bk = &bucket{}
				buckets[key] = bk
			}
			bk.n++
			bk.r += r
			bk.g += g
			bk.b += b
		}
	}
	list := make([]*bucket, 0, len(buckets))
	for _, b := range buckets {
		list = append(list, b)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].n > list[j].n })

	var out []rgb
	for _, b := range list {
		c := rgb{b.r / b.n, b.g / b.n, b.b / b.n}
		if len(out) == 1 {
			d := out[0]
			if (c.r-d.r)*(c.r-d.r)+(c.g-d.g)*(c.g-d.g)+(c.b-d.b)*(c.b-d.b) < 60*60 {
				continue
			}
		}
		out = append(out, c)
		if len(out) == 2 {
			break
		}
	}
	return out
}

// tshEventName reads the tournament name TSH is currently showing, from
// <TSH>/out/program_state.json next to the layout folder.
func tshEventName(layout string) string {
	data, err := os.ReadFile(filepath.Join(filepath.Dir(layout), "out", "program_state.json"))
	if err != nil {
		return ""
	}
	var s struct {
		TournamentInfo struct {
			TournamentName string `json:"tournamentName"`
		} `json:"tournamentInfo"`
	}
	if json.Unmarshal(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), &s) != nil {
		return ""
	}
	return strings.TrimSpace(s.TournamentInfo.TournamentName)
}
