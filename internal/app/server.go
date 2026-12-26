package app

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"ncm/internal/noir"
)

//go:embed web
var webFiles embed.FS

const maxBody = 64 << 20

// Handler serves the web UI and its API. It is meant for a loopback address only.
func (a *App) Handler() http.Handler {
	web, err := fs.Sub(webFiles, "web")
	if err != nil {
		panic(err) // the directory is embedded, so this cannot fail at run time
	}
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(web))
	api := func(pattern string, fn func(*http.Request) (any, error)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, maxBody)
			v, err := fn(r)
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				v = map[string]string{"error": err.Error()}
			}
			json.NewEncoder(w).Encode(v)
		})
	}
	api("GET /api/catalog", func(*http.Request) (any, error) {
		return map[string]any{"modes": noir.Modes, "screens": noir.Screens, "keys": noir.Keys, "actions": noir.ActionGroups(),
			"customMode": noir.ModeCustom, "colorSlots": noir.ColorSlots, "maxFrames": noir.MaxFrames, "maxZoom": noir.MaxZoom}, nil
	})
	api("GET /api/status", func(*http.Request) (any, error) { return a.Status() })
	api("GET /api/state", func(*http.Request) (any, error) { return a.State() })
	api("GET /api/battery", func(*http.Request) (any, error) { return a.Battery() })
	api("PUT /api/settings", func(r *http.Request) (any, error) {
		return nil, a.UpdateSettings(func(s *noir.Settings) error { return decode(r, s) })
	})
	api("PUT /api/keymap", func(r *http.Request) (any, error) {
		m := map[int]string{}
		if err := decode(r, &m); err != nil {
			return nil, err
		}
		return nil, a.SetKeymap(m)
	})
	api("PUT /api/macros", func(r *http.Request) (any, error) {
		var v struct {
			Macros []noir.Macro
			Keymap map[int]string
		}
		if err := decode(r, &v); err != nil {
			return nil, err
		}
		return nil, a.SetMacros(v.Macros, v.Keymap)
	})
	api("PUT /api/colors/{slot}", func(r *http.Request) (any, error) {
		slot, err := strconv.Atoi(r.PathValue("slot"))
		if err != nil {
			return nil, err
		}
		m := map[int]noir.RGB{}
		if err := decode(r, &m); err != nil {
			return nil, err
		}
		return nil, a.SetColors(slot, m)
	})
	api("PUT /api/clock", func(*http.Request) (any, error) { return nil, a.SyncClock() })
	api("POST /api/screen/preview", func(r *http.Request) (any, error) {
		frames, ms, err := decodeScreen(r)
		if err != nil {
			return nil, err
		}
		out := make([][]byte, len(frames))
		for i := range frames {
			out[i] = frames[i][:]
		}
		return map[string]any{"frames": out, "frameMs": ms}, nil
	})
	api("PUT /api/screen", func(r *http.Request) (any, error) {
		var v struct {
			Frames  [][]byte
			FrameMS int
		}
		if err := decode(r, &v); err != nil {
			return nil, err
		}
		frames := make([]noir.Frame, len(v.Frames))
		for i, f := range v.Frames {
			if len(f) != len(frames[i]) {
				return nil, fmt.Errorf("frame %d has %d bytes instead of %d", i+1, len(f), len(frames[i]))
			}
			frames[i] = noir.Frame(f)
		}
		return nil, a.SetScreen(frames, v.FrameMS)
	})
	api("POST /api/screen/save", func(r *http.Request) (any, error) {
		b, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		path, err := savePicture(b)
		return map[string]string{"path": path}, err
	})
	api("POST /api/backup", func(*http.Request) (any, error) {
		path, err := a.Backup()
		return map[string]string{"path": path, "name": filepath.Base(path)}, err
	})
	api("PUT /api/restore", func(r *http.Request) (any, error) {
		b, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		return nil, a.Restore(b)
	})
	// CrossOriginProtection stops other websites from sending changes. The host check stops
	// a site that points its own name at 127.0.0.1 from reading the API.
	return http.NewCrossOriginProtection().Handler(localOnly(mux))
}

// savePicture writes a PNG to the Downloads folder. The page cannot do this itself, because the
// app windows have no download manager.
func savePicture(b []byte) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, "Downloads")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "timeless82-"+time.Now().Format("2006-01-02T15-04-05.000")+".png")
	return path, os.WriteFile(path, b, 0o644)
}

func localOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		if host != "localhost" && host != "127.0.0.1" {
			http.Error(w, "NCM only answers on localhost", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func decode(r *http.Request, v any) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	return d.Decode(v)
}

func decodeScreen(r *http.Request) ([]noir.Frame, int, error) {
	q := r.URL.Query()
	threshold, err := strconv.Atoi(q.Get("threshold"))
	if err != nil {
		return nil, 0, errors.New("threshold is not a number")
	}
	b, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, 0, err
	}
	var area noir.Area
	if q.Has("zoom") {
		for name, v := range map[string]*float64{"x": &area.X, "y": &area.Y, "zoom": &area.Zoom} {
			if *v, err = strconv.ParseFloat(q.Get(name), 64); err != nil {
				return nil, 0, fmt.Errorf("area %s is not a number", name)
			}
		}
	}
	return noir.DecodeScreen(b, noir.ScreenOptions{Area: area, Fit: noir.Fit(q.Get("fit")), Threshold: threshold, Invert: q.Get("invert") == "1", Dither: q.Get("dither") == "1"})
}
