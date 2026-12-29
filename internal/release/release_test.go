package release

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// serve stands for GitHub: its API answers latest, and its downloads serve files by tag and name.
func serve(t *testing.T, latest string, files map[string]string) GitHub {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("the request carried a token")
		}
		_, _ = w.Write([]byte(latest)) //nolint:errcheck // a failed write fails the test's read
	})
	mux.HandleFunc("GET /download/{tag}/{file}", func(w http.ResponseWriter, r *http.Request) {
		content, ok := files[r.PathValue("tag")+"/"+r.PathValue("file")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(content)) //nolint:errcheck // a failed write fails the test's read
	})
	server := httptest.NewTLSServer(mux)
	t.Cleanup(server.Close)
	return GitHub{HTTP: server.Client(), Newest: server.URL + "/api/releases/latest", Downloads: server.URL + "/download", Most: mostBytes}
}

func TestLatest_IsTheTagOfTheNewestRelease(t *testing.T) {
	github := serve(t, `{"tag_name": "v0.2.0", "name": "ng v0.2.0", "assets": []}`, nil)

	tag, err := github.Latest(t.Context())

	if err != nil || tag != "v0.2.0" {
		t.Errorf("Latest() = %q, %v, want v0.2.0", tag, err)
	}
}

func TestLatest_FailsSayingWhy(t *testing.T) {
	tests := []struct {
		name   string
		answer string
		want   string
	}{
		{name: "an answer that is not JSON", answer: "<html>", want: "read the latest release"},
		{name: "an answer with no tag", answer: `{"name": "ng"}`, want: "names no tag"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := serve(t, tt.answer, nil).Latest(t.Context())

			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want one saying %q", err, tt.want)
			}
		})
	}
}

func TestDownload_IsTheFileOfTheTaggedRelease(t *testing.T) {
	github := serve(t, "", map[string]string{"v0.2.0/checksums.txt": "abc  ng-darwin-arm64\n"})

	content, err := github.Download(t.Context(), "v0.2.0", "checksums.txt")

	if err != nil || string(content) != "abc  ng-darwin-arm64\n" {
		t.Errorf("Download() = %q, %v, want the file", content, err)
	}
}

func TestDownload_AMissingFileFailsWithGitHubsStatus(t *testing.T) {
	_, err := serve(t, "", nil).Download(t.Context(), "v0.2.0", "checksums.txt")

	if err == nil || !strings.Contains(err.Error(), "404 Not Found") {
		t.Errorf("err = %v, want one naming 404 Not Found", err)
	}
}

func TestDownload_RefusesATagThatIsNotAReleaseBeforeAskingForIt(t *testing.T) {
	for _, tag := range []string{"../../evil", "v1.0.0/../x", "v1.0.0?x=1", ""} {
		t.Run(tag, func(t *testing.T) {
			github := GitHub{HTTP: &http.Client{Transport: failingTransport{t}}, Newest: "https://example.test", Downloads: "https://example.test"}

			_, err := github.Download(t.Context(), tag, "checksums.txt")

			if err == nil || !strings.Contains(err.Error(), "not a release") {
				t.Errorf("err = %v, want a refusal of the tag", err)
			}
		})
	}
}

func TestDownload_RefusesAFileLargerThanTheLimit(t *testing.T) {
	github := serve(t, "", map[string]string{"v0.2.0/ng-darwin-arm64": strings.Repeat("x", 11)})
	github.Most = 10

	_, err := github.Download(t.Context(), "v0.2.0", "ng-darwin-arm64")

	if err == nil || !strings.Contains(err.Error(), "over 10 bytes") {
		t.Errorf("err = %v, want one saying it is over 10 bytes", err)
	}
}

func TestDownload_TakesAFileAtTheLimit(t *testing.T) {
	github := serve(t, "", map[string]string{"v0.2.0/ng-darwin-arm64": strings.Repeat("x", 10)})
	github.Most = 10

	content, err := github.Download(t.Context(), "v0.2.0", "ng-darwin-arm64")

	if err != nil || len(content) != 10 {
		t.Errorf("Download() = %d bytes, %v, want 10", len(content), err)
	}
}

func TestCheckRedirect_FollowsOnlyHTTPS(t *testing.T) {
	tests := []struct {
		name    string
		to      string
		refused bool
	}{
		{name: "to GitHub's file host", to: "https://release-assets.githubusercontent.com/x"},
		{name: "to plain HTTP", to: "http://release-assets.githubusercontent.com/x", refused: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			to, err := url.Parse(tt.to)
			if err != nil {
				t.Fatal(err)
			}

			err = checkRedirect(&http.Request{URL: to}, nil)

			if (err != nil) != tt.refused {
				t.Errorf("checkRedirect(%s) = %v, want refused %t", tt.to, err, tt.refused)
			}
		})
	}
}

func TestCheckRedirect_StopsAfterTenHops(t *testing.T) {
	to, err := url.Parse("https://example.test/x")
	if err != nil {
		t.Fatal(err)
	}

	err = checkRedirect(&http.Request{URL: to}, make([]*http.Request, 10))

	if err == nil {
		t.Error("checkRedirect followed an eleventh hop")
	}
}

func TestNew_AsksGitHubOverHTTPS(t *testing.T) {
	github := New()

	for _, address := range []string{github.Newest, github.Downloads} {
		if !strings.HasPrefix(address, "https://") {
			t.Errorf("address %s is not HTTPS", address)
		}
	}
	if github.HTTP.Timeout == 0 || github.HTTP.CheckRedirect == nil || github.Most == 0 {
		t.Errorf("client = %+v and most %d, want a timeout, checked redirects and a limit", github.HTTP, github.Most)
	}
}

type failingTransport struct{ t *testing.T }

func (f failingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	f.t.Errorf("asked for %s", r.URL)
	return nil, errors.New("no network in this test")
}
