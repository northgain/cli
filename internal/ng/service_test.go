package ng

import (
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
		{name: "a word of digits before the version", service: "mail-2-1", ok: true},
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
			err := checkServiceName(tt.service)

			if (err == nil) != tt.ok {
				t.Errorf("checkServiceName(%q) = %v, want ok %t", tt.service, err, tt.ok)
			}
		})
	}
}

func TestServiceOf(t *testing.T) {
	tests := []struct {
		name string
		path string
		want string
		ok   bool
	}{
		{name: "in the root's .ng", path: ".ng/services/postgres-18/service.toml", want: "postgres-18", ok: true},
		{name: "in an app's .ng", path: "apps/api/.ng/services/redis-8/service.toml", want: "redis-8", ok: true},
		{name: "a name the check refuses later", path: ".ng/services/Postgres/service.toml", want: "Postgres", ok: true},
		{name: "another file of the service", path: ".ng/services/postgres-18/ng-service"},
		{name: "a file deeper in the service", path: ".ng/services/postgres-18/conf/service.toml"},
		{name: "a services folder outside .ng", path: "apps/services/postgres-18/service.toml"},
		{name: "a folder whose name ends in .ng", path: "apps/x.ng/services/postgres-18/service.toml"},
		{name: "no service folder", path: ".ng/services/service.toml"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := ServiceOf(tt.path)

			if ok != tt.ok || ok && got != tt.want {
				t.Errorf("ServiceOf(%q) = %q, %t, want %q, %t", tt.path, got, ok, tt.want, tt.ok)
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
		{
			name:    "a long name with the longest tag and a digest",
			service: Service{Name: "edge-1", Image: strings.Repeat("a", 255) + ":" + strings.Repeat("t", 128) + "@sha256:" + strings.Repeat("a", 64), Ports: []int{1}},
		},
		{
			name:    "a name past 255 with the longest tag and a digest",
			service: Service{Name: "edge-1", Image: strings.Repeat("a", 256) + ":" + strings.Repeat("t", 128) + "@sha256:" + strings.Repeat("a", 64), Ports: []int{1}},
			want:    "names the image",
		},
		{name: "ports at both ends of the range", service: Service{Name: "edge-1", Image: "edge", Ports: []int{1, 65535}}},
		{name: "a name ng refuses", service: Service{Name: "postgres", Image: "postgres:18-alpine", Ports: []int{5432}}, want: `service "postgres" must be`},
		{name: "no image", service: Service{Name: "postgres-18", Ports: []int{5432}}, want: "has no image"},
		{name: "an image that reads as an option", service: Service{Name: "postgres-18", Image: "--privileged", Ports: []int{5432}}, want: `names the image "--privileged"`},
		{name: "an image with a capital letter", service: Service{Name: "postgres-18", Image: "Postgres:18", Ports: []int{5432}}, want: `names the image "Postgres:18"`},
		{name: "an image with a space", service: Service{Name: "postgres-18", Image: "postgres 18", Ports: []int{5432}}, want: `names the image "postgres 18"`},
		{name: "an image with two dots together", service: Service{Name: "postgres-18", Image: "my..postgres", Ports: []int{5432}}, want: `names the image "my..postgres"`},
		{name: "an image ending in a dash", service: Service{Name: "postgres-18", Image: "postgres-", Ports: []int{5432}}, want: `names the image "postgres-"`},
		{name: "no ports", service: Service{Name: "postgres-18", Image: "postgres:18-alpine"}, want: "has no ports"},
		{name: "port 0", service: Service{Name: "postgres-18", Image: "postgres:18-alpine", Ports: []int{0}}, want: "lists port 0, which is not from 1 to 65535"},
		{name: "port 65536", service: Service{Name: "postgres-18", Image: "postgres:18-alpine", Ports: []int{65536}}, want: "lists port 65536, which is not from 1 to 65535"},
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
		{name: "a secret it did not print", reply: `{"values": {"url": "x"}, "secret": ["password"]}`, wantErr: `has a secret, "password", that values does not hold`},
		{name: "a secret named twice", reply: `{"values": {"password": "x"}, "secret": ["password", "password"]}`, wantErr: `names the secret "password" twice`},
		{name: "no values", reply: `{"secret": []}`, wantErr: "has no values"},
		{name: "no secret", reply: `{"values": {"url": "x"}}`, wantErr: "has no secret"},
		{name: "a value that is not text", reply: `{"values": {"port": 5432}, "secret": []}`, wantErr: "is not one JSON object"},
		{name: "a key ng does not know", reply: `{"values": {}, "secret": [], "extra": 1}`, wantErr: "is not one JSON object"},
		{name: "two objects", reply: `{"values": {}, "secret": []} {}`, wantErr: "holds more than one JSON object"},
		{name: "an empty value name", reply: `{"values": {"": "x"}, "secret": []}`, wantErr: `has a value named "", which is not a letter, then`},
		{name: "a value name holding a control character", reply: `{"values": {"url\u001b[2J": "x"}, "secret": []}`, wantErr: `has a value named "url\x1b[2J"`},
		{name: "a value holding a NUL", reply: `{"values": {"url": "a\u0000b"}, "secret": []}`, wantErr: `has a value, "url", that holds a NUL character`},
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

func TestParseServiceReply_ASecretHoldingANULIsNamedNotShown(t *testing.T) {
	_, err := ParseServiceReply([]byte(`{"values": {"password": "hunter2\u0000"}, "secret": ["password"]}`))

	if err == nil || strings.Contains(err.Error(), "hunter2") || !strings.Contains(err.Error(), `"password"`) {
		t.Errorf("ParseServiceReply() error = %v, want the value named and not shown", err)
	}
}

func TestServiceMappings_Check(t *testing.T) {
	tests := []struct {
		name     string
		mappings ServiceMappings
		want     string
	}{
		{
			name:     "two services, each value its own variable",
			mappings: ServiceMappings{"postgres-18": {"url": "DATABASE_URL"}, "redis-8": {"url": "REDIS_URL", "prefix": "CACHE_PREFIX"}},
		},
		{name: "a service ng cannot name", mappings: ServiceMappings{"postgres": {"url": "DATABASE_URL"}}, want: `services."postgres": service "postgres" must be`},
		{
			name:     "a value name holding a line end",
			mappings: ServiceMappings{"redis-8": {"url\nok": "REDIS_URL"}},
			want:     `services.redis-8 names a value "url\nok", which is not a letter, then`,
		},
		{name: "an empty value name", mappings: ServiceMappings{"redis-8": {"": "REDIS_URL"}}, want: `services.redis-8 names a value "", which`},
		{
			name:     "a variable that is not a variable's name",
			mappings: ServiceMappings{"redis-8": {"url": "REDIS-URL"}},
			want:     `services.redis-8.url names "REDIS-URL", which is not a variable's name`,
		},
		{
			name:     "two values of one service in one variable",
			mappings: ServiceMappings{"redis-8": {"url": "REDIS", "password": "REDIS"}},
			want:     "services.redis-8.password and services.redis-8.url both name REDIS",
		},
		{
			name:     "values of two services in one variable",
			mappings: ServiceMappings{"postgres-18": {"url": "DATABASE_URL"}, "postgres-19": {"url": "DATABASE_URL"}},
			want:     "services.postgres-18.url and services.postgres-19.url both name DATABASE_URL",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.mappings.Check()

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

func TestServiceMappings_Env(t *testing.T) {
	values := ServiceValues{
		Plain:  map[string]string{"url": "redis://redis-8", "prefix": "ng-42:"},
		Secret: map[string]Secret{"password": NewSecret("hunter2")},
	}
	tests := []struct {
		name     string
		mappings ServiceMappings
		values   ServiceValues
		plain    map[string]string
		secrets  map[string]string
		wantErr  string
	}{
		{
			name:     "every value",
			mappings: ServiceMappings{"redis-8": {"url": "REDIS_URL", "prefix": "CACHE_PREFIX", "password": "REDIS_PASSWORD"}},
			values:   values,
			plain:    map[string]string{"REDIS_URL": "redis://redis-8", "CACHE_PREFIX": "ng-42:"},
			secrets:  map[string]string{"REDIS_PASSWORD": "hunter2"},
		},
		{
			name:     "a value left out",
			mappings: ServiceMappings{"redis-8": {"url": "REDIS_URL"}},
			values:   values,
			plain:    map[string]string{"REDIS_URL": "redis://redis-8"},
			secrets:  map[string]string{},
		},
		{
			name:     "a service the app maps nothing of",
			mappings: ServiceMappings{"postgres-18": {"url": "DATABASE_URL"}},
			values:   values,
			plain:    map[string]string{},
			secrets:  map[string]string{},
		},
		{
			name:     "a value the service did not print",
			mappings: ServiceMappings{"redis-8": {"uri": "REDIS_URL"}},
			values:   values,
			wantErr:  `services.redis-8.uri: "uri" is not a value redis-8 printed: pick from password, prefix, url`,
		},
		{
			name:     "a value of a service that printed none",
			mappings: ServiceMappings{"redis-8": {"url": "REDIS_URL"}},
			wantErr:  `services.redis-8.url: "url" is not a value redis-8 printed, and it printed none`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.mappings.Env("redis-8", tt.values)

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
