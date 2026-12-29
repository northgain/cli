// Package release reads ng's releases from GitHub, over HTTPS with no token, since northgain/cli is public.
package release

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/northgain/cli/internal/ng"
)

const (
	latest    = "https://api.github.com/repos/northgain/cli/releases/latest"
	downloads = "https://github.com/northgain/cli/releases/download"
	// A slow line still fetches a binary of tens of megabytes well inside this.
	timeout = 10 * time.Minute
	// Far above the size of a release's binary, and small enough to hold in memory.
	mostBytes = 256 << 20
	// Far above the size of GitHub's answer about one release.
	mostAnswer = 1 << 20
	// The most redirects followed, as Go's own client allows.
	mostRedirects = 10
)

// GitHub is where ng is released. LatestURL is the address of its latest release, and Most is the largest file it downloads, in bytes.
type GitHub struct {
	HTTP      *http.Client
	LatestURL string
	Downloads string
	Most      int64
}

// New reads the releases of northgain/cli.
func New() GitHub {
	return GitHub{HTTP: &http.Client{Timeout: timeout, CheckRedirect: checkRedirect}, LatestURL: latest, Downloads: downloads, Most: mostBytes}
}

// Latest is the tag of the newest release, which GitHub never makes a draft or a pre-release.
func (g GitHub) Latest(ctx context.Context) (string, error) {
	body, err := g.get(ctx, g.LatestURL, mostAnswer)
	if err != nil {
		return "", err
	}
	var release struct {
		Tag string `json:"tag_name"`
	}
	if err := json.Unmarshal(body, &release); err != nil {
		return "", fmt.Errorf("read the latest release: %w", err)
	}
	if release.Tag == "" {
		return "", errors.New("read the latest release: GitHub's answer names no tag")
	}
	return release.Tag, nil
}

// Download returns file of the release of version.
func (g GitHub) Download(ctx context.Context, version ng.Version, file string) ([]byte, error) {
	return g.get(ctx, g.Downloads+"/"+version.String()+"/"+url.PathEscape(file), g.Most)
}

// get reads the answer at address, refusing one over most bytes.
func (g GitHub) get(ctx context.Context, address string, most int64) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, fmt.Errorf("ask for %s: %w", address, err)
	}
	request.Header.Set("User-Agent", "ng")
	response, err := g.HTTP.Do(request)
	if err != nil {
		return nil, fmt.Errorf("ask for %s: %w", address, err)
	}
	defer response.Body.Close() //nolint:errcheck // only read
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ask for %s: GitHub answered %s", address, response.Status)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, most+1))
	switch {
	case err != nil:
		return nil, fmt.Errorf("read %s: %w", address, err)
	case int64(len(body)) > most:
		return nil, fmt.Errorf("read %s: it is over %d bytes", address, most)
	}
	return body, nil
}

// checkRedirect follows GitHub to the host that serves a release's files, and never off HTTPS.
func checkRedirect(next *http.Request, via []*http.Request) error {
	switch {
	case len(via) >= mostRedirects:
		return fmt.Errorf("stopped after %d redirects", mostRedirects)
	case next.URL.Scheme != "https":
		return fmt.Errorf("refused a redirect to %s, which is not HTTPS", next.URL.Redacted())
	}
	return nil
}
