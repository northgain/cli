package ng

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestCheckServiceName(t *testing.T) {
	tests := []struct {
		name    string
		service string
		ok      bool
	}{
		{name: "a word and its version", service: "postgres-18", ok: true},
		{name: "words and a version", service: "mail-catcher-1", ok: true},
		{name: "a word holding digits", service: "s3-mock-2", ok: true},
		{name: "40 characters", service: strings.Repeat("a", 37) + "-18", ok: true},
		{name: "41 characters", service: strings.Repeat("a", 38) + "-18"},
		{name: "no version", service: "postgres"},
		{name: "a version run into the word", service: "postgres18"},
		{name: "a version that is not a number", service: "postgres-18a"},
		{name: "a dotted version", service: "postgres-18.1"},
		{name: "only a version", service: "18"},
		{name: "a leading dash", service: "-postgres-18"},
		{name: "two dashes together", service: "mail--catcher-1"},
		{name: "a capital letter", service: "Postgres-18"},
		{name: "an underscore", service: "mail_catcher-1"},
		{name: "a slash", service: "../postgres-18"},
		{name: "empty", service: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := CheckServiceName(tt.service)

			if (err == nil) != tt.ok {
				t.Errorf("CheckServiceName(%q) = %v, want ok %t", tt.service, err, tt.ok)
			}
		})
	}
}

func TestService_Check(t *testing.T) {
	tests := []struct {
		name    string
		service Service
		want    string
	}{
		{name: "an image and a port", service: Service{Name: "postgres-18", Image: "postgres:18-alpine", Ports: []int{5432}}},
		{
			name:    "an image on a registry, by digest, and two ports",
			service: Service{Name: "mail-catcher-1", Image: "registry.example.com:5000/mail/catcher@sha256:" + strings.Repeat("a", 64), Ports: []int{1025, 8025}},
		},
		{name: "ports at both ends of the range", service: Service{Name: "edge-1", Image: "edge", Ports: []int{1, 65535}}},
		{name: "a name ng refuses", service: Service{Name: "postgres", Image: "postgres:18-alpine", Ports: []int{5432}}, want: `service "postgres"`},
		{name: "no image", service: Service{Name: "postgres-18", Ports: []int{5432}}, want: "has no image"},
		{name: "an image that reads as an option", service: Service{Name: "postgres-18", Image: "--privileged", Ports: []int{5432}}, want: `image "--privileged"`},
		{name: "an image with a capital letter", service: Service{Name: "postgres-18", Image: "Postgres:18", Ports: []int{5432}}, want: `image "Postgres:18"`},
		{name: "an image with a space", service: Service{Name: "postgres-18", Image: "postgres 18", Ports: []int{5432}}, want: `image "postgres 18"`},
		{name: "no ports", service: Service{Name: "postgres-18", Image: "postgres:18-alpine"}, want: "has no ports"},
		{name: "port 0", service: Service{Name: "postgres-18", Image: "postgres:18-alpine", Ports: []int{0}}, want: "port 0 is not from 1 to 65535"},
		{name: "port 65536", service: Service{Name: "postgres-18", Image: "postgres:18-alpine", Ports: []int{65536}}, want: "port 65536 is not from 1 to 65535"},
		{name: "a port twice", service: Service{Name: "postgres-18", Image: "postgres:18-alpine", Ports: []int{5432, 5432}}, want: "lists port 5432 twice"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.service.Check()

			got := ""
			if err != nil {
				got = err.Error()
			}
			if tt.want == "" && got != "" || !strings.Contains(got, tt.want) {
				t.Errorf("Check() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestParseServiceReply(t *testing.T) {
	tests := []struct {
		name    string
		reply   string
		plain   map[string]string
		secrets map[string]string
		wantErr string
	}{
		{
			name:    "values with one secret",
			reply:   `{"values": {"url": "postgres://agent@postgres-18/agent", "password": "hunter2"}, "secret": ["password"]}`,
			plain:   map[string]string{"url": "postgres://agent@postgres-18/agent"},
			secrets: map[string]string{"password": "hunter2"},
		},
		{
			name:    "no secret",
			reply:   `{"values": {"url": "smtp://mail-catcher-1:1025"}, "secret": []}`,
			plain:   map[string]string{"url": "smtp://mail-catcher-1:1025"},
			secrets: map[string]string{},
		},
		{
			name:    "every value a secret",
			reply:   `{"values": {"url": "redis://agent:hunter2@redis-8"}, "secret": ["url"]}`,
			plain:   map[string]string{},
			secrets: map[string]string{"url": "redis://agent:hunter2@redis-8"},
		},
		{name: "a secret it did not print", reply: `{"values": {"url": "x"}, "secret": ["password"]}`, wantErr: `secret names "password", which values does not hold`},
		{name: "no values", reply: `{"secret": []}`, wantErr: "has no values"},
		{name: "no secret", reply: `{"values": {"url": "x"}}`, wantErr: "has no secret"},
		{name: "a value that is not text", reply: `{"values": {"port": 5432}, "secret": []}`, wantErr: "is not one JSON object"},
		{name: "a key ng does not know", reply: `{"values": {}, "secret": [], "extra": 1}`, wantErr: "is not one JSON object"},
		{name: "two objects", reply: `{"values": {}, "secret": []} {}`, wantErr: "holds more than one JSON object"},
		{name: "not JSON", reply: `url=x`, wantErr: "is not one JSON object"},
		{name: "a value holding a NUL", reply: `{"values": {"url": "a\u0000b"}, "secret": []}`, wantErr: `value "url" holds a NUL character`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseServiceReply([]byte(tt.reply))

			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("ParseServiceReply() error = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseServiceReply() error = %v", err)
			}
			if !reflect.DeepEqual(got.Plain, tt.plain) {
				t.Errorf("Plain = %v, want %v", got.Plain, tt.plain)
			}
			if revealed := reveal(got.Secret); !reflect.DeepEqual(revealed, tt.secrets) {
				t.Errorf("Secret = %v, want %v", revealed, tt.secrets)
			}
		})
	}
}

func TestParseServiceReply_NeverShowsASecretValue(t *testing.T) {
	tests := []struct {
		name  string
		reply string
	}{
		{name: "printed", reply: `{"values": {"password": "hunter2"}, "secret": ["password"]}`},
		{name: "in an error", reply: `{"values": {"password": "hunter2\u0000"}, "secret": ["password"]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseServiceReply([]byte(tt.reply))

			for _, shown := range []string{fmt.Sprintf("%v %+v %#v", got, got, got), fmt.Sprint(err)} {
				if strings.Contains(shown, "hunter2") {
					t.Errorf("shown %q, which holds the secret", shown)
				}
			}
		})
	}
}

func TestServiceValues_Env(t *testing.T) {
	reply := ServiceValues{
		Plain:  map[string]string{"url": "redis://redis-8", "prefix": "ng-42:"},
		Secret: map[string]Secret{"password": NewSecret("hunter2")},
	}
	tests := []struct {
		name      string
		variables map[string]string
		plain     map[string]string
		secrets   map[string]string
		wantErr   string
	}{
		{
			name:      "every value",
			variables: map[string]string{"url": "REDIS_URL", "prefix": "CACHE_PREFIX", "password": "REDIS_PASSWORD"},
			plain:     map[string]string{"REDIS_URL": "redis://redis-8", "CACHE_PREFIX": "ng-42:"},
			secrets:   map[string]string{"REDIS_PASSWORD": "hunter2"},
		},
		{
			name:      "a value left out",
			variables: map[string]string{"url": "REDIS_URL"},
			plain:     map[string]string{"REDIS_URL": "redis://redis-8"},
			secrets:   map[string]string{},
		},
		{
			name:      "nothing mapped",
			variables: map[string]string{},
			plain:     map[string]string{},
			secrets:   map[string]string{},
		},
		{
			name:      "a value the service did not print",
			variables: map[string]string{"uri": "REDIS_URL"},
			wantErr:   `[services.redis-8] maps "uri", which redis-8 did not print; it printed "password", "prefix", "url"`,
		},
		{
			name:      "a variable that is not a variable's name",
			variables: map[string]string{"url": "REDIS-URL"},
			wantErr:   `[services.redis-8] maps "url" to "REDIS-URL", which is not a variable's name`,
		},
		{
			name:      "two values in one variable",
			variables: map[string]string{"url": "REDIS", "password": "REDIS"},
			wantErr:   `[services.redis-8] maps both "password" and "url" to REDIS`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := reply.Env("redis-8", tt.variables)

			if tt.wantErr != "" {
				if err == nil || err.Error() != tt.wantErr {
					t.Fatalf("Env() error = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Env() error = %v", err)
			}
			if !reflect.DeepEqual(got.Plain, tt.plain) {
				t.Errorf("Plain = %v, want %v", got.Plain, tt.plain)
			}
			if revealed := reveal(got.Secret); !reflect.DeepEqual(revealed, tt.secrets) {
				t.Errorf("Secret = %v, want %v", revealed, tt.secrets)
			}
		})
	}
}

func reveal(secrets map[string]Secret) map[string]string {
	revealed := map[string]string{}
	for name, secret := range secrets {
		revealed[name] = secret.Reveal()
	}
	return revealed
}
