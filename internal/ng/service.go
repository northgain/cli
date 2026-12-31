package ng

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// ServiceSettingsName is the file in a service's folder that names its image and ports.
const ServiceSettingsName = "service.toml"

const (
	repoServicesDir = NgFolder + "/services"

	maxServiceName = 40
	// maxImage is Docker's 255 for the name, then a tag of 128 and a digest.
	maxImage = 255 + len(":") + 128 + len("@sha256:") + 64
	maxPort  = 65535

	valueNameRule = "is not a letter, then at most 63 letters, digits, _ and -"
)

// imagePart is one part of an image's path, as Docker reads it: letters and digits, joined by one dot, one or two underscores, or dashes.
const imagePart = `[a-z0-9]+(?:(?:\.|__?|-+)[a-z0-9]+)*`

var (
	serviceName = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*-[0-9]+$`)
	// valueName is a name a service gives a value it prints, and the key an app maps it by, so it prints as written.
	valueName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,63}$`)
	// imageReference is Docker's [host[:port]/]path[:tag][@digest]. It starts with a letter or digit, so it never reads as an option.
	imageReference = regexp.MustCompile(`^` + imagePart + `(?::[0-9]+)?(?:/` + imagePart + `)*` +
		`(?::[A-Za-z0-9_][A-Za-z0-9_.-]{0,127})?(?:@sha256:[0-9a-f]{64})?$`)
)

// CheckServiceName refuses a service's name that cannot name its container and volumes.
func CheckServiceName(name string) error {
	if len(name) > maxServiceName || !serviceName.MatchString(name) {
		return fmt.Errorf("service %q must be lowercase words joined by dashes, ending in its version, such as postgres-18, and at most %d characters",
			name, maxServiceName)
	}
	return nil
}

// ServiceOf reads a service's name from where its service.toml sits in a repo, <app>/.ng/services/<name>/service.toml.
// It reports false for any other file. The name is not checked yet.
func ServiceOf(path string) (name string, ok bool) {
	_, name, inside, ok := serviceFileOf(path)
	return name, ok && inside == ServiceSettingsName
}

// serviceFileOf splits the path of a file in a service's folder, <app>/.ng/services/<name>/<inside>, into the folder, the service's name and the path inside the folder.
// It reports false for a file in no service's folder.
func serviceFileOf(path string) (folder, name, inside string, ok bool) {
	app, inServices, ok := inNgFolder(path, repoServicesDir)
	if !ok {
		return "", "", "", false
	}
	name, inside, ok = strings.Cut(inServices, "/")
	if !ok || name == "" || inside == "" {
		return "", "", "", false
	}
	return app + repoServicesDir + "/" + name, name, inside, true
}

// Service is one shared service, as its folder and its service.toml describe it.
type Service struct {
	// Repo is the one the service is of, which alone uses it. A service.toml does not say it, so it is empty until its checkout's repo is known.
	Repo Repo
	// Name is its folder's, and carries its version, such as postgres-18.
	Name string
	// Image is the stock image its container runs, such as postgres:18-alpine.
	Image string
	// Ports are the ones an agent's firewall lets it reach the service on.
	Ports []int
}

// Check refuses a service whose name, image or ports ng cannot use. Each error but a bad name's completes "the service".
func (s Service) Check() error {
	if err := CheckServiceName(s.Name); err != nil {
		return err
	}
	switch {
	case s.Image == "":
		return errors.New("has no image")
	case len(s.Image) > maxImage || !imageReference.MatchString(s.Image):
		return fmt.Errorf("names the image %q, which is not an image's name, such as postgres:18-alpine", s.Image)
	case len(s.Ports) == 0:
		return errors.New("has no ports")
	}
	for i, port := range s.Ports {
		switch {
		case port < 1 || port > maxPort:
			return fmt.Errorf("lists port %d, which is not from 1 to %d", port, maxPort)
		case slices.Contains(s.Ports[:i], port):
			return fmt.Errorf("lists port %d twice", port)
		}
	}
	return nil
}

// ServiceValues are what a service's add-agent printed for one agent, each by the name the service gave it. No name is both plain and secret.
type ServiceValues struct {
	Plain  map[string]string
	Secret map[string]Secret
}

type serviceReply struct {
	Values *map[string]string `json:"values"`
	Secret *[]string          `json:"secret"`
}

// ParseServiceReply reads what a service's add-agent prints: one JSON object holding values, and secret, the names of those that hold a password.
// Each error completes "the reply".
func ParseServiceReply(reply []byte) (ServiceValues, error) {
	var got serviceReply
	if err := decodeReply(reply, &got); err != nil {
		return ServiceValues{}, err
	}
	switch {
	case got.Values == nil:
		return ServiceValues{}, errors.New("has no values")
	case got.Secret == nil:
		return ServiceValues{}, errors.New("has no secret")
	}
	secret := map[string]bool{}
	for _, name := range *got.Secret {
		if _, ok := (*got.Values)[name]; !ok {
			return ServiceValues{}, fmt.Errorf("has a secret, %q, that values does not hold", name)
		}
		if secret[name] {
			return ServiceValues{}, fmt.Errorf("names the secret %q twice", name)
		}
		secret[name] = true
	}
	values := ServiceValues{Plain: map[string]string{}, Secret: map[string]Secret{}}
	for _, name := range slices.Sorted(maps.Keys(*got.Values)) {
		value := (*got.Values)[name]
		switch {
		case !valueName.MatchString(name):
			return ServiceValues{}, fmt.Errorf("has a value named %q, which %s", name, valueNameRule)
		case HasNUL(value):
			return ServiceValues{}, fmt.Errorf("has a value, %q, that holds a NUL character", name)
		case secret[name]:
			values.Secret[name] = NewSecret(value)
		default:
			values.Plain[name] = value
		}
	}
	return values, nil
}

// ServiceMappings are an app's [services.<name>] tables: for each service it uses, the variable each value it needs goes in.
type ServiceMappings map[string]map[string]string

// Check refuses a service ng cannot name, a value name ng does not take, a variable that is not a variable's name, and a variable two values go in, across every service.
// Each error names the table, services.<service>, or the key in it.
func (m ServiceMappings) Check() error {
	takenBy := map[string]string{}
	for _, service := range slices.Sorted(maps.Keys(m)) {
		if err := CheckServiceName(service); err != nil {
			return fmt.Errorf("services.%s: %w", strconv.Quote(service), err)
		}
		for _, value := range slices.Sorted(maps.Keys(m[service])) {
			key := mappingKey(service, value)
			if !valueName.MatchString(value) {
				return fmt.Errorf("services.%s names a value %q, which %s", service, value, valueNameRule)
			}
			variable := m[service][value]
			if !IsEnvName(variable) {
				return fmt.Errorf("%s names %q, which is not a variable's name", key, variable)
			}
			if other, taken := takenBy[variable]; taken {
				return fmt.Errorf("%s and %s both name %s", other, key, variable)
			}
			takenBy[variable] = key
		}
	}
	return nil
}

func mappingKey(service, value string) string {
	return "services." + service + "." + value
}

// ServiceEnv is what an agent is handed from its services, each value by the variable its app maps it to.
type ServiceEnv struct {
	Plain  map[string]string
	Secret map[string]Secret
}

// Env names each value of service the app maps, by its variable in m, which Check took. A value the app does not map is left out.
func (m ServiceMappings) Env(service string, values ServiceValues) (ServiceEnv, error) {
	env := ServiceEnv{Plain: map[string]string{}, Secret: map[string]Secret{}}
	for _, name := range slices.Sorted(maps.Keys(m[service])) {
		variable := m[service][name]
		if plain, ok := values.Plain[name]; ok {
			env.Plain[variable] = plain
		} else if secret, ok := values.Secret[name]; ok {
			env.Secret[variable] = secret
		} else {
			printed := slices.Concat(slices.Collect(maps.Keys(values.Plain)), slices.Collect(maps.Keys(values.Secret)))
			slices.Sort(printed)
			return ServiceEnv{}, fmt.Errorf("%s: %w", mappingKey(service, name),
				NameError{What: "a value " + service + " printed", Name: name, Valid: printed, Empty: "it printed none"})
		}
	}
	return env, nil
}

// serviceFolder is a service's folder in a checkout, as ng check finds it: its service.toml and, when it has one, its ng-service.
type serviceFolder struct {
	// Path is the folder's, from the checkout, such as apps/api/.ng/services/postgres-18.
	Path     string
	Name     string
	Settings RepoFile
	Script   *RepoFile
}

// serviceFoldersIn finds each folder among files that holds a service.toml, in the order of its path. A file of any other name is not part of a copy.
func serviceFoldersIn(files []RepoFile) []serviceFolder {
	byPath := map[string]*serviceFolder{}
	scripts := map[string]RepoFile{}
	for _, file := range files {
		folder, name, inside, ok := serviceFileOf(file.Path)
		switch {
		case ok && inside == ServiceSettingsName:
			byPath[folder] = &serviceFolder{Path: folder, Name: name, Settings: file}
		case ok && inside == ServiceScriptName:
			scripts[folder] = file
		}
	}
	folders := make([]serviceFolder, 0, len(byPath))
	for _, at := range slices.Sorted(maps.Keys(byPath)) {
		folder := *byPath[at]
		if script, ok := scripts[at]; ok {
			folder.Script = &script
		}
		folders = append(folders, folder)
	}
	return folders
}

// MostServiceScript is the largest ng-service ng runs, in bytes: far more than any needs, so a folder that holds something else is refused.
const MostServiceScript = 64 << 10

// ServiceRead is one copy of a service as ng reads it for a start or a check: the copy, with Where always set, or why it cannot be used.
// Name is the folder's, so a copy that could not be read still names its service.
type ServiceRead struct {
	Name    string
	Copy    ServiceCopy
	Problem string
}

// ServiceReads reads each copy of a service in files, its service.toml through settings, which reads one strictly and refuses a service ng cannot use.
// A copy with no ng-service, or one larger than MostServiceScript, cannot be used.
func ServiceReads(files RepoFiles, settings func(Repo, RepoFile) (Service, error)) []ServiceRead {
	var reads []ServiceRead
	for _, folder := range serviceFoldersIn(files.Files) {
		where := files.Repo.FileWhere(folder.Path)
		read := ServiceRead{Name: folder.Name, Copy: ServiceCopy{Where: where}}
		service, err := settings(files.Repo, folder.Settings)
		switch {
		case err != nil:
			read.Problem = err.Error()
		case folder.Script == nil:
			read.Problem = where + ": holds no " + ServiceScriptName
		case len(folder.Script.Data) > MostServiceScript:
			read.Problem = where + "/" + ServiceScriptName + ": larger than " + strconv.Itoa(MostServiceScript) + " bytes"
		default:
			read.Copy.Service, read.Copy.Script = service, folder.Script.Data
		}
		reads = append(reads, read)
	}
	return reads
}

// ServiceNames is the name of every service reads define that ng can use, in order.
func ServiceNames(reads []ServiceRead) []string {
	var names []string
	for _, read := range reads {
		if CheckServiceName(read.Name) == nil && !slices.Contains(names, read.Name) {
			names = append(names, read.Name)
		}
	}
	slices.Sort(names)
	return names
}

// PickServiceCopy is the one copy of the service named name that reads describe, or why a start refuses them: a copy it cannot read, a place
// it could not read that may hide one, or copies that differ. It reports false when there is no copy of name and nothing hides one.
func PickServiceCopy(reads []ServiceRead, unread []Unread, name string) (ServiceCopy, *Diagnostic, bool) {
	c, copies := serviceCopy{name: name}, serviceCopies(reads)
	if at := slices.IndexFunc(copies, func(c serviceCopy) bool { return c.name == name }); at >= 0 {
		c = copies[at]
	}
	if refused := c.refusal(unread); refused != nil {
		return ServiceCopy{}, refused, true
	}
	if len(c.alike) == 0 {
		return ServiceCopy{}, nil, false
	}
	return c.alike[0][0], nil, true
}

// serviceCopy is every copy of one service, in groups of copies a start runs as one, and the copies it cannot use.
type serviceCopy struct {
	name string
	// alike are the groups, each in the order of where, and ordered by their first copy.
	alike    [][]ServiceCopy
	unusable []ServiceRead
}

// serviceCopies groups the copies of each service, by name.
func serviceCopies(reads []ServiceRead) []serviceCopy {
	byName := map[string][]ServiceRead{}
	for _, read := range reads {
		byName[read.Name] = append(byName[read.Name], read)
	}
	var copies []serviceCopy
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		c := serviceCopy{name: name}
		named := byName[name]
		slices.SortFunc(named, func(a, b ServiceRead) int { return strings.Compare(a.Copy.Where, b.Copy.Where) })
		for _, read := range named {
			if read.Problem != "" {
				c.unusable = append(c.unusable, read)
				continue
			}
			at := slices.IndexFunc(c.alike, func(group []ServiceCopy) bool { return group[0].Same(read.Copy) })
			if at < 0 {
				c.alike = append(c.alike, []ServiceCopy{read.Copy})
				continue
			}
			c.alike[at] = append(c.alike[at], read.Copy)
		}
		copies = append(copies, c)
	}
	return copies
}

// refusal is why a start refuses the copies, which ng check fails the service for, or nil: one it cannot use, one a place not read may hide, or copies that differ.
func (c serviceCopy) refusal(unread []Unread) *Diagnostic {
	if len(c.unusable) > 0 {
		problems := make([]string, 0, len(c.unusable))
		for _, read := range c.unusable {
			problems = append(problems, Printable(read.Problem))
		}
		return &Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonUnusable,
			Summary:  "ng cannot use every copy of " + Printable(c.name),
			Detail:   strings.Join(problems, "; "),
			Fix:      "fix the file named, or add the " + ServiceScriptName + " a copy lacks",
		}
	}
	if hiding := unreadIn(c, unread); len(hiding) > 0 {
		return &Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonUnusable,
			Summary:  "ng could not read every copy of " + Printable(c.name),
			Detail:   "it could not read " + InWords(hiding),
			Fix:      "make each place named readable, and a file of at most the size named, not a link",
		}
	}
	if len(c.alike) < 2 {
		return nil
	}
	groups := make([]string, 0, len(c.alike))
	for _, group := range c.alike {
		where := make([]string, 0, len(group))
		for _, copied := range group {
			where = append(where, copied.Where)
		}
		groups = append(groups, InWords(where))
	}
	// ng cannot know which copy is right, so the fix is advice, not a command.
	return &Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonAlreadyExists,
		Summary:  "the copies of " + Printable(c.name) + " differ",
		Detail:   "one copy is in " + strings.Join(groups, ", another in "),
		Fix:      "make every copy the same, or give the one that changed a new version",
	}
}
