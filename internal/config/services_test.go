package config

import (
	"reflect"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
)

func TestService_ReadsServiceTOMLStrictly(t *testing.T) {
	repo := ngtest.Repo("git@github.com:northgain/monorepo.git")
	const path = "apps/api/.ng/services/postgres-18/service.toml"
	const source = "github.com/northgain/monorepo/" + path
	tests := []struct {
		name    string
		path    string
		text    string
		want    ng.Service
		wantErr string
	}{
		{
			name: "an image and its ports, named by its folder",
			path: path,
			text: "image = \"postgres:18-alpine\"\nports = [5432]\n",
			want: ng.Service{Name: "postgres-18", Image: "postgres:18-alpine", Ports: []int{5432}},
		},
		{
			name:    "a key ng does not know",
			path:    path,
			text:    "image = \"postgres:18-alpine\"\nports = [5432]\nvolume = \"/data\"\n",
			wantErr: source + ": ng does not know the key volume",
		},
		{
			name:    "a port that is not a number",
			path:    path,
			text:    "image = \"postgres:18-alpine\"\nports = [\"5432\"]\n",
			wantErr: source + ": toml: ",
		},
		{
			name:    "a service ng cannot use",
			path:    path,
			text:    "image = \"postgres:18-alpine\"\n",
			wantErr: source + ": has no ports",
		},
		{
			name:    "a file that is not a service's",
			path:    "apps/api/.ng/services/postgres-18/ng-service",
			text:    "image = \"postgres:18-alpine\"\nports = [5432]\n",
			wantErr: "github.com/northgain/monorepo/apps/api/.ng/services/postgres-18/ng-service: is not a service's service.toml",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := New(t.TempDir(), nil).Service(repo, ng.RepoFile{Path: tt.path, Data: []byte(tt.text)})

			if tt.wantErr != "" {
				if err == nil || !strings.HasPrefix(err.Error(), tt.wantErr) {
					t.Fatalf("Service() error = %v, want it to start %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Service() error = %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Service() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestAppServices_ReadsAppTOMLStrictly(t *testing.T) {
	repo := ngtest.Repo("git@github.com:northgain/monorepo.git")
	const source = "github.com/northgain/monorepo/apps/api/.ng/app.toml"
	tests := []struct {
		name    string
		text    string
		want    ng.ServiceMappings
		wantErr string
	}{
		{
			name: "a table for each service, one with no value mapped",
			text: "[services.redis-8]\nurl = \"REDIS_URL\"\nprefix = \"CACHE_PREFIX\"\n[services.postgres-18]\n",
			want: ng.ServiceMappings{"redis-8": {"url": "REDIS_URL", "prefix": "CACHE_PREFIX"}, "postgres-18": {}},
		},
		{name: "an empty file names no service"},
		{name: "a key ng does not know", text: "name = \"api\"\n", wantErr: source + ": ng does not know the key name"},
		{name: "a number in place of the services table", text: "services = 5\n", wantErr: source + ": services must be a table"},
		{name: "a list of services", text: "services = [\"redis-8\"]\n", wantErr: source + ": services must be a table"},
		{name: "a list of tables", text: "[[services]]\n", wantErr: source + ": services must be a table"},
		{name: "a variable in place of a service's table", text: "[services]\nredis-8 = \"REDIS_URL\"\n", wantErr: source + ": services.redis-8 must be a table"},
		{name: "a table written on one line", text: "services = { redis-8 = { url = \"REDIS_URL\" } }\n", want: ng.ServiceMappings{"redis-8": {"url": "REDIS_URL"}}},
		{name: "a table written as dotted keys", text: "services.redis-8.url = \"REDIS_URL\"\n", want: ng.ServiceMappings{"redis-8": {"url": "REDIS_URL"}}},
		{name: "a mapping ng cannot use", text: "[services.redis-8]\nurl = \"REDIS-URL\"\n", wantErr: source + ": services.redis-8.url names \"REDIS-URL\""},
		{name: "a number where a variable's name goes", text: "[services.redis-8]\nurl = 5\n", wantErr: source + ": toml: "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := New(t.TempDir(), nil).AppServices(repo, ng.RepoFile{Path: "apps/api/.ng/app.toml", Data: []byte(tt.text)})

			if tt.wantErr != "" {
				if err == nil || !strings.HasPrefix(err.Error(), tt.wantErr) {
					t.Fatalf("AppServices() error = %v, want it to start %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("AppServices() error = %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("AppServices() = %v, want %v", got, tt.want)
			}
		})
	}
}
