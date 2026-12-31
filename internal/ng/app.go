package ng

import (
	"maps"
	"slices"
)

const (
	// AppSettingsName is the file in an app's .ng that names the services the app uses.
	AppSettingsName = "app.toml"
	// AppPathspec matches every app.toml in a repo, in its root .ng and in each app's.
	AppPathspec = ":(glob)**/" + NgFolder + "/" + AppSettingsName
)

// App is one app of a repo, as its app.toml describes it.
type App struct {
	// Path is its app.toml's, from the repo's root.
	Path     string
	Services ServiceMappings
}

// RepoApps is the apps of one repo. Apps of two repos never share a variable, so each repo's are kept apart.
type RepoApps struct {
	Repo Repo
	Apps []App
}

// ReadApps reads each app.toml read from repo, its services through mappings, which reads one strictly and checks it.
// It reports every file ng cannot use and every variable two apps put different values in, and leaves out a file in a folder SkipsFolder names.
func ReadApps(repo Repo, read FilesRead, mappings func(Repo, RepoFile) (ServiceMappings, error)) (RepoApps, []Diagnostic) {
	found := RepoApps{Repo: repo}
	var problems []Diagnostic
	refuse := func(path string, why error) {
		problems = append(problems, repo.unusableFile(path, why))
	}
	for _, path := range slices.DeleteFunc(slices.Clone(read.NotFiles), InSkippedFolder) {
		refuse(path, NotAFile(path))
	}
	for _, path := range slices.DeleteFunc(slices.Clone(read.TooLarge), InSkippedFolder) {
		refuse(path, FileTooLarge(path))
	}
	for _, file := range read.Files {
		if InSkippedFolder(file.Path) {
			continue
		}
		services, err := mappings(repo, file)
		if err != nil {
			refuse(file.Path, err)
			continue
		}
		found.Apps = append(found.Apps, App{Path: file.Path, Services: services})
	}
	return found, append(problems, found.clashes()...)
}

// Services is the name of every service an app of the repo uses, in order, each once.
func (r RepoApps) Services() []string {
	names := map[string]bool{}
	for _, app := range r.Apps {
		for name := range app.Services {
			names[name] = true
		}
	}
	return slices.Sorted(maps.Keys(names))
}

// clashes refuses each variable that apps put different values in, naming every app that sets it.
func (r RepoApps) clashes() []Diagnostic {
	type source struct {
		key, where string
	}
	byVariable := map[string][]source{}
	for _, app := range r.Apps {
		for service, values := range app.Services {
			for value, variable := range values {
				byVariable[variable] = append(byVariable[variable], source{key: mappingKey(service, value), where: r.Repo.FileWhere(app.Path)})
			}
		}
	}
	var clashes []Diagnostic
	for _, variable := range slices.Sorted(maps.Keys(byVariable)) {
		sources := byVariable[variable]
		if !slices.ContainsFunc(sources, func(s source) bool { return s.key != sources[0].key }) {
			continue
		}
		set := make([]string, 0, len(sources))
		for _, s := range sources {
			set = append(set, s.where+" sets it from "+s.key)
		}
		clashes = append(clashes, Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonAlreadyExists,
			Summary:  "apps of " + Printable(r.Repo.Name) + " put different values in " + variable,
			Detail:   InWords(set),
			Fix:      "give each value a variable of its own on the default branch of " + Printable(r.Repo.Name),
		})
	}
	return clashes
}
