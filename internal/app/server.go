package app

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"ncm/internal/focus"
	"ncm/internal/noir"
	"ncm/internal/remap"
)

const (
	maxBody    = 64 << 20
	headerWait = 10 * time.Second
	finishWait = 30 * time.Second
)

//go:embed web
var webFiles embed.FS

var errInvalidRequest = noir.Refuse("the request is not valid; reload the page and try again")

// Serve answers on l until ctx ends, then lets a change that is on its way to the keyboard
// finish.
func (a *App) Serve(ctx context.Context, l net.Listener) error {
	handler, err := a.Handler()
	if err != nil {
		return err
	}

	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: headerWait,
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	a.resumeRules()
	a.resumeLive(ctx)

	finished := make(chan error, 1)
	go func() {
		<-ctx.Done()

		finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishWait)
		defer cancel()

		finished <- srv.Shutdown(finish)
	}()

	if err := srv.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve the page: %w", err)
	}

	err = <-finished
	a.endRules()
	a.StopDisplay()
	a.StopLive()

	return err
}

// Handler serves the web UI and its API. It is meant for a loopback address only.
func (a *App) Handler() (http.Handler, error) {
	web, err := fs.Sub(webFiles, "web")
	if err != nil {
		return nil, fmt.Errorf("open the page's files: %w", err)
	}

	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(web))
	mux.Handle("GET /api/catalog", endpoint(getCatalog))
	mux.Handle("GET /api/status", endpoint(a.getStatus))
	mux.Handle("GET /api/contents", endpoint(a.getContents))
	mux.Handle("GET /api/battery", endpoint(a.getBattery))
	mux.Handle("PUT /api/settings", endpoint(a.putSettings))
	mux.Handle("PUT /api/keymap", endpoint(a.putKeymap))
	mux.Handle("PUT /api/macros", endpoint(a.putMacros))
	mux.Handle("PUT /api/colors/{slot}", endpoint(a.putColors))
	mux.Handle("GET /api/live", endpoint(a.getLive))
	mux.Handle("PUT /api/live", endpoint(a.putLive))
	mux.Handle("GET /api/live-display", endpoint(a.getLiveDisplay))
	mux.Handle("PUT /api/live-display", endpoint(a.putLiveDisplay))
	mux.Handle("GET /api/rules", endpoint(a.getRules))
	mux.Handle("PUT /api/rules", endpoint(a.putRules))
	mux.Handle("PUT /api/rules/on", endpoint(a.putRulesOn))
	mux.Handle("POST /api/rules/allow", endpoint(a.postRulesAllow))
	mux.Handle("POST /api/focus", endpoint(a.postFocus))
	mux.Handle("PUT /api/clock", endpoint(a.putClock))
	mux.Handle("POST /api/screen/preview", endpoint(previewScreen))
	mux.Handle("PUT /api/screen", endpoint(a.putScreen))
	mux.Handle("POST /api/screen/save", endpoint(saveScreen))
	mux.Handle("POST /api/backup", endpoint(a.postBackup))
	mux.Handle("PUT /api/restore", endpoint(a.putRestore))
	mux.Handle("POST /api/setup", endpoint(a.postSetup))
	mux.Handle("PUT /api/setup", endpoint(a.putSetup))
	mux.Handle("GET /api/app", endpoint(a.getApp))
	mux.Handle("PUT /api/app", endpoint(a.putApp))
	mux.Handle("PUT /api/app/login", endpoint(a.putLogin))
	mux.Handle("GET /api/app/update", endpoint(a.getUpdate))
	mux.Handle("POST /api/app/quit", endpoint(a.postQuit))

	// CrossOriginProtection stops other websites from sending changes. The host check stops
	// a site that points its own name at 127.0.0.1 from reading the API.
	return http.NewCrossOriginProtection().Handler(localOnly(mux)), nil
}

// endpoint answers with the returned value as JSON, or with a message for the error.
type endpoint func(r *http.Request) (any, error)

func (fn endpoint) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	res, err := fn(r)

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		res = map[string]string{"error": message(r.Pattern, err)}
	}

	if err := json.NewEncoder(w).Encode(res); err != nil {
		slog.Warn("send answer", "request", r.Pattern, "error", err)
	}
}

func getCatalog(*http.Request) (any, error) {
	return map[string]any{
		"modes":      noir.Modes,
		"screens":    noir.Screens,
		"keys":       noir.Keys,
		"actions":    noir.ActionGroups(),
		"customMode": noir.ModeCustom,
		"colorSlots": noir.ColorSlots,
		"maxFrames":  noir.MaxFrames,
		"maxZoom":    noir.MaxZoom,
	}, nil
}

func (a *App) getStatus(r *http.Request) (any, error) {
	s, err := a.Status(r.Context())
	if err != nil {
		return nil, err
	}

	s.WriteBlocked = sentence(s.WriteBlocked)

	return s, nil
}

func (a *App) getContents(r *http.Request) (any, error) {
	return a.Contents(r.Context())
}

func (a *App) getBattery(r *http.Request) (any, error) {
	return a.Battery(r.Context())
}

func (a *App) putSettings(r *http.Request) (any, error) {
	return nil, a.UpdateSettings(r.Context(), func(s *noir.Settings) error {
		return decode(r, s)
	})
}

func (a *App) putKeymap(r *http.Request) (any, error) {
	req := map[int]string{}
	if err := decode(r, &req); err != nil {
		return nil, err
	}

	return nil, a.SetKeymap(r.Context(), req)
}

func (a *App) putMacros(r *http.Request) (any, error) {
	var req struct {
		Macros []noir.Macro   `json:"macros"`
		Keymap map[int]string `json:"keymap"`
	}
	if err := decode(r, &req); err != nil {
		return nil, err
	}

	return nil, a.SetMacros(r.Context(), req.Macros, req.Keymap)
}

func (a *App) putColors(r *http.Request) (any, error) {
	slot, err := strconv.ParseUint(r.PathValue("slot"), 10, 8)
	if err != nil {
		return nil, errInvalidRequest
	}

	req := map[int]noir.RGB{}
	if err := decode(r, &req); err != nil {
		return nil, err
	}

	return nil, a.SetColors(r.Context(), uint8(slot), req)
}

func (a *App) getLive(*http.Request) (any, error) {
	return a.Live(), nil
}

func (a *App) putLive(r *http.Request) (any, error) {
	source, err := liveSource(r)
	if err != nil {
		return nil, err
	}

	if source == "" {
		if err := a.EndLive(); err != nil {
			return nil, err
		}

		return a.Live(), nil
	}
	if err := a.StartLive(r.Context(), source); err != nil {
		return nil, err
	}

	return a.Live(), nil
}

func (a *App) getLiveDisplay(*http.Request) (any, error) {
	return a.Display(), nil
}

func (a *App) putLiveDisplay(r *http.Request) (any, error) {
	source, err := liveSource(r)
	if err != nil {
		return nil, err
	}

	if source == "" {
		a.StopDisplay()
		return a.Display(), nil
	}
	if err := a.StartDisplay(r.Context(), source); err != nil {
		return nil, err
	}

	return a.Display(), nil
}

func (a *App) getRules(r *http.Request) (any, error) {
	return a.Rules(r.Context())
}

func (a *App) putRules(r *http.Request) (any, error) {
	var rules remap.Rules
	if err := decode(r, &rules); err != nil {
		return nil, err
	}

	return nil, a.SetRules(rules)
}

func (a *App) putRulesOn(r *http.Request) (any, error) {
	var on bool
	if err := decode(r, &on); err != nil {
		return nil, err
	}
	if on {
		return nil, a.StartRules()
	}

	return nil, a.StopRules()
}

func (a *App) postRulesAllow(r *http.Request) (any, error) {
	return nil, a.typed.Allow(r.Context())
}

func (a *App) postFocus(r *http.Request) (any, error) {
	return nil, focus.Install(r.Context())
}

// liveSource returns nothing when the page asks to stop.
func liveSource(r *http.Request) (string, error) {
	var req struct {
		Source string `json:"source"`
	}
	err := decode(r, &req)

	return req.Source, err
}

func (a *App) putClock(r *http.Request) (any, error) {
	return nil, a.SyncClock(r.Context())
}

func previewScreen(r *http.Request) (any, error) {
	options, err := screenOptions(r)
	if err != nil {
		return nil, err
	}

	picture, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, errInvalidRequest
	}

	frames, frameMS, err := noir.DecodeScreen(picture, options)
	if err != nil {
		return nil, err
	}

	res := make([][]byte, len(frames))
	for i := range frames {
		res[i] = frames[i][:]
	}

	return map[string]any{
		"frames":  res,
		"frameMs": frameMS,
	}, nil
}

func screenOptions(r *http.Request) (noir.ScreenOptions, error) {
	q := r.URL.Query()
	threshold, err := strconv.Atoi(q.Get("threshold"))
	if err != nil {
		return noir.ScreenOptions{}, errInvalidRequest
	}

	var area noir.Area
	if q.Has("zoom") {
		for name, field := range map[string]*float64{
			"x":    &area.X,
			"y":    &area.Y,
			"zoom": &area.Zoom,
		} {
			if *field, err = strconv.ParseFloat(q.Get(name), 64); err != nil {
				return noir.ScreenOptions{}, errInvalidRequest
			}
		}
	}

	return noir.ScreenOptions{
		Fit:       noir.Fit(q.Get("fit")),
		Area:      area,
		Threshold: threshold,
		Invert:    q.Get("invert") == "1",
		Dither:    q.Get("dither") == "1",
	}, nil
}

func (a *App) putScreen(r *http.Request) (any, error) {
	var req struct {
		Frames  [][]byte `json:"frames"`
		FrameMS int      `json:"frameMs"`
	}
	if err := decode(r, &req); err != nil {
		return nil, err
	}

	frames := make([]noir.Frame, len(req.Frames))
	for i, f := range req.Frames {
		if len(f) != len(frames[i]) {
			return nil, errInvalidRequest
		}

		frames[i] = noir.Frame(f)
	}

	return nil, a.SetScreen(r.Context(), frames, req.FrameMS)
}

func saveScreen(r *http.Request) (any, error) {
	picture, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, errInvalidRequest
	}

	path, err := saveDownload("", ".png", picture)
	if err != nil {
		return nil, err
	}

	return map[string]string{"path": path}, nil
}

// saveDownload writes a file to the Downloads folder. The page cannot do this itself, because the
// app windows have no download manager.
func saveDownload(kind string, extension string, data []byte) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find home folder: %w", err)
	}

	dir := filepath.Join(home, "Downloads")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create Downloads folder: %w", err)
	}

	path := filepath.Join(dir, "timeless82-"+kind+time.Now().Format("2006-01-02T15-04-05.000")+extension)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", fmt.Errorf("save download: %w", err)
	}

	return path, nil
}

func (a *App) postBackup(r *http.Request) (any, error) {
	path, err := a.Backup(r.Context())
	if err != nil {
		return nil, err
	}

	return map[string]string{
		"path": path,
		"name": filepath.Base(path),
	}, nil
}

func (a *App) putRestore(r *http.Request) (any, error) {
	backup, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, errInvalidRequest
	}

	return nil, a.Restore(r.Context(), backup)
}

func (a *App) postSetup(r *http.Request) (any, error) {
	setup, err := a.Setup(r.Context())
	if err != nil {
		return nil, err
	}

	path, err := saveDownload("setup-", ".json", setup)
	if err != nil {
		return nil, err
	}

	return map[string]string{"path": path}, nil
}

func (a *App) putSetup(r *http.Request) (any, error) {
	setup, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, errInvalidRequest
	}

	return nil, a.UseSetup(r.Context(), setup)
}

func (a *App) getApp(*http.Request) (any, error) {
	return a.About()
}

func (a *App) putApp(r *http.Request) (any, error) {
	return nil, a.SetOptions(func(o *Options) error { return decode(r, o) })
}

func (a *App) putLogin(r *http.Request) (any, error) {
	var on bool
	if err := decode(r, &on); err != nil {
		return nil, err
	}

	return nil, a.SetOpenAtLogin(on)
}

func (a *App) getUpdate(r *http.Request) (any, error) {
	return a.CheckUpdate(r.Context())
}

func (a *App) postQuit(*http.Request) (any, error) {
	if a.Window == nil {
		return nil, errInvalidRequest
	}

	// Quitting waits for this answer.
	go a.Window.Quit()

	return nil, nil
}

func decode(r *http.Request, v any) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return errInvalidRequest
	}

	return nil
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
