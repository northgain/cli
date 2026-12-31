package ng

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestReadApps(t *testing.T) {
	repo := Repo{Name: "github.com/northgain/monorepo"}
	const inRepo = "github.com/northgain/monorepo/"
	const fix = "correct it on the default branch of github.com/northgain/monorepo"
	postgres := ServiceMappings{"postgres-18": {"url": "DATABASE_URL"}}
	bad := func(path, why string) Diagnostic {
		return Diagnostic{Severity: SeverityError, Reason: ReasonUnusable, Summary: "ng cannot use " + inRepo + path, Detail: why, Fix: fix}
	}
	link := func(path string) Diagnostic { return bad(path, NotAFile(path).Error()) }
	tests := []struct {
		name         string
		apps         map[string]ServiceMappings
		notFiles     []string
		tooLarge     []string
		wantServices []string
		want         []Diagnostic
	}{
		{name: "a repo with no app.toml uses no service"},
		{name: "an app.toml that names no service uses none", apps: map[string]ServiceMappings{".ng/app.toml": nil}},
		{
			name:         "the services of every app, each once",
			apps:         map[string]ServiceMappings{".ng/app.toml": postgres, "apps/web/.ng/app.toml": {"redis-8": {"url": "REDIS_URL"}, "postgres-18": {"url": "DATABASE_URL"}}},
			wantServices: []string{"postgres-18", "redis-8"},
		},
		{
			name:         "a service whose values no app maps is still used",
			apps:         map[string]ServiceMappings{".ng/app.toml": {"redis-8": {}}},
			wantServices: []string{"redis-8"},
		},
		{
			name:         "one value in a variable of its own for each app",
			apps:         map[string]ServiceMappings{"apps/api/.ng/app.toml": postgres, "apps/web/.ng/app.toml": {"postgres-18": {"url": "DB_URL"}}},
			wantServices: []string{"postgres-18"},
		},
		{
			name: "values of two services in one variable, naming every file that sets it",
			apps: map[string]ServiceMappings{
				"apps/api/.ng/app.toml": postgres,
				"apps/job/.ng/app.toml": postgres,
				"apps/web/.ng/app.toml": {"postgres-19": {"url": "DATABASE_URL"}},
			},
			wantServices: []string{"postgres-18", "postgres-19"},
			want: []Diagnostic{{
				Severity: SeverityError, Reason: ReasonAlreadyExists, Summary: "apps of github.com/northgain/monorepo put different values in DATABASE_URL",
				Detail: inRepo + "apps/api/.ng/app.toml sets it from services.postgres-18.url, " + inRepo + "apps/job/.ng/app.toml sets it from services.postgres-18.url and " +
					inRepo + "apps/web/.ng/app.toml sets it from services.postgres-19.url",
				Fix: "give each value a variable of its own on the default branch of github.com/northgain/monorepo",
			}},
		},
		{
			name:         "two values of one service in one variable",
			apps:         map[string]ServiceMappings{"a/.ng/app.toml": {"redis-8": {"url": "REDIS"}}, "b/.ng/app.toml": {"redis-8": {"prefix": "REDIS"}}},
			wantServices: []string{"redis-8"},
			want: []Diagnostic{{
				Severity: SeverityError, Reason: ReasonAlreadyExists, Summary: "apps of github.com/northgain/monorepo put different values in REDIS",
				Detail: inRepo + "a/.ng/app.toml sets it from services.redis-8.url and " + inRepo + "b/.ng/app.toml sets it from services.redis-8.prefix",
				Fix:    "give each value a variable of its own on the default branch of github.com/northgain/monorepo",
			}},
		},
		{
			name:         "every file it cannot use, beside the ones it can",
			apps:         map[string]ServiceMappings{"a/.ng/app.toml": postgres, "bad/.ng/app.toml": nil, "worse/.ng/app.toml": nil},
			notFiles:     []string{"link/.ng/app.toml"},
			tooLarge:     []string{"large/.ng/app.toml"},
			wantServices: []string{"postgres-18"},
			want: []Diagnostic{
				link("link/.ng/app.toml"),
				bad("large/.ng/app.toml", "large/.ng/app.toml: larger than 65536 bytes"),
				bad("bad/.ng/app.toml", "not TOML"),
				bad("worse/.ng/app.toml", "not TOML"),
			},
		},
		{
			name:     "code a repo only carries is left out, whatever its app.toml is",
			apps:     map[string]ServiceMappings{"vendor/bad/.ng/app.toml": nil, "web/node_modules/x/.ng/app.toml": postgres},
			notFiles: []string{"vendor/link/.ng/app.toml"},
			tooLarge: []string{".cache/large/.ng/app.toml"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			read := FilesRead{NotFiles: tt.notFiles, TooLarge: tt.tooLarge}
			for path := range tt.apps {
				read.Files = append(read.Files, RepoFile{Path: path})
			}
			slices.SortFunc(read.Files, func(a, b RepoFile) int { return strings.Compare(a.Path, b.Path) })
			mappings := func(_ Repo, file RepoFile) (ServiceMappings, error) {
				if m := tt.apps[file.Path]; m != nil || file.Path == ".ng/app.toml" {
					return m, nil
				}
				return nil, errors.New("not TOML")
			}

			got, problems := ReadApps(repo, read, mappings)

			if services := got.Services(); !slices.Equal(services, tt.wantServices) {
				t.Errorf("Services() = %q, want %q", services, tt.wantServices)
			}
			if !reflect.DeepEqual(problems, tt.want) {
				t.Errorf("problems = %+v,\nwant %+v", problems, tt.want)
			}
		})
	}
}
