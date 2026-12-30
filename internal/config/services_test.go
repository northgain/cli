package config

import (
	"reflect"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/ng"
)

func TestService_ReadsServiceTOMLStrictly(t *testing.T) {
	const source = "github.com/northgain/monorepo/apps/api/.ng/services/postgres-18/service.toml"
	tests := []struct {
		name    string
		service string
		text    string
		want    ng.Service
		wantErr string
	}{
		{
			name:    "an image and its ports",
			service: "postgres-18",
			text:    "image = \"postgres:18-alpine\"\nports = [5432]\n",
			want:    ng.Service{Name: "postgres-18", Image: "postgres:18-alpine", Ports: []int{5432}},
		},
		{
			name:    "a key ng does not know",
			service: "postgres-18",
			text:    "image = \"postgres:18-alpine\"\nports = [5432]\nvolume = \"/data\"\n",
			wantErr: source + ": ng does not know the key volume",
		},
		{
			name:    "a port that is not a number",
			service: "postgres-18",
			text:    "image = \"postgres:18-alpine\"\nports = [\"5432\"]\n",
			wantErr: source + ": toml: ",
		},
		{
			name:    "no ports",
			service: "postgres-18",
			text:    "image = \"postgres:18-alpine\"\n",
			wantErr: source + ": has no ports",
		},
		{
			name:    "a folder name ng refuses",
			service: "postgres",
			text:    "image = \"postgres:18-alpine\"\nports = [5432]\n",
			wantErr: source + `: service "postgres" must be`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := New(t.TempDir(), nil).Service(tt.service, source, []byte(tt.text))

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
