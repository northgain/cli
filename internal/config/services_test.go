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
