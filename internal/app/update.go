package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"slices"
	"time"
)

const (
	releasesURL = "https://github.com/haikelz/ncm/releases"
	updateWait  = 10 * time.Second
)

var errReleases = errors.New("read NCM's newest release")

// Update has no Version when this NCM is the newest.
type Update struct {
	Version string `json:"version"`
	URL     string `json:"url"`
}

// CheckUpdate reads where GitHub's link to the newest release leads. It sends nothing about this
// computer or keyboard.
func (a *App) CheckUpdate(ctx context.Context) (Update, error) {
	ctx, cancel := context.WithTimeout(ctx, updateWait)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodHead, a.releasesURL+"/latest", nil)
	if err != nil {
		return Update{}, fmt.Errorf("%w: %w", errReleases, err)
	}

	client := http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	res, err := client.Do(req)
	if err != nil {
		return Update{}, fmt.Errorf("%w: %w", errReleases, err)
	}
	defer func() { _ = res.Body.Close() }()

	latest, ok := parseVersion(path.Base(res.Header.Get("Location")))
	if !ok {
		return Update{}, fmt.Errorf("%w: got %s to %q", errReleases, res.Status, res.Header.Get("Location"))
	}

	current, _ := parseVersion("v" + a.Version)
	if slices.Compare(latest[:], current[:]) <= 0 {
		return Update{}, nil
	}

	return Update{
		Version: fmt.Sprintf("%d.%d.%d", latest[0], latest[1], latest[2]),
		URL:     releasesURL + "/latest",
	}, nil
}

func parseVersion(tag string) ([3]int, bool) {
	var v [3]int
	n, err := fmt.Sscanf(tag, "v%d.%d.%d", &v[0], &v[1], &v[2])

	return v, err == nil && n == len(v)
}
