package ng

import (
	"slices"
	"strconv"
	"strings"
)

// LoginCheck is a request to a provider that proves a credential works without spending it, such as listing models.
type LoginCheck struct {
	// URL is fetched with GET.
	URL string
	// Header carries the credential, after Scheme: "Authorization" and "Bearer ".
	Header string
	Scheme string
	// Fixed are headers sent as they are, each "Name: value".
	Fixed []string
	// Refused is each status the provider answers a credential it does not accept with.
	Refused []int
}

// BearerCheck fetches url with the credential as a bearer token, sending fixed as they are.
// The provider answers a credential it does not accept with one of refused.
func BearerCheck(url string, fixed []string, refused ...int) LoginCheck {
	return LoginCheck{URL: url, Header: "Authorization", Scheme: "Bearer ", Fixed: fixed, Refused: refused}
}

// LoginCommand logs in to harness, and to provider when it is not empty.
func LoginCommand(harness, provider string) string {
	if provider == "" {
		return "ng harness login " + harness
	}
	return "ng harness login " + harness + " " + provider
}

// providerLoginCommand is the command that logs in to provider on a harness of that many providers, naming the provider only when there is a choice.
func providerLoginCommand(harness, provider string, providers int) string {
	if providers > 1 {
		return LoginCommand(harness, provider)
	}
	return LoginCommand(harness, "")
}

// CheckFailed warns that the login to provider on harness could not be checked, and why.
func CheckFailed(harness Harness, provider Provider, why string) Diagnostic {
	return Diagnostic{
		Severity: SeverityWarning,
		Reason:   ReasonCheckFailed,
		Summary:  "The " + provider.ID + " login of " + harness.Name() + " could not be checked",
		Detail:   Printable(why),
	}
}

// LoginReply is what an agent's container found when it asked a provider about the login it holds.
type LoginReply struct {
	// Missing means the container holds no login to the provider.
	Missing bool
	// Status is the HTTP status the provider answered with, and 0 when no answer came.
	Status int
	// Saw is why no answer came.
	Saw string
}

// CheckedLogins is the providers whose logins a start checks, for an agent on harness with model.
// A model named "<provider>/<name>" names its provider, as does a harness with one; Named then reports true.
// Otherwise the harness may use any provider, so all are checked.
func CheckedLogins(harness Harness, model string) (providers []Provider, named bool) {
	all := harness.Providers()
	if len(all) == 1 {
		return all, true
	}
	if p, ok := FindProvider(harness, modelProvider(model)); ok {
		return []Provider{p}, true
	}
	return all, false
}

// modelProvider is the provider a model names before its slash, and is empty when it names none.
func modelProvider(model string) string {
	if provider, _, named := strings.Cut(model, "/"); named {
		return provider
	}
	return ""
}

// LoginProblems says what the agent, made now, could not use of found's logins.
// A login its model needs that is not good, or no good login at all, is an error; any other malformed login is a warning.
func (a Agent) LoginProblems(found HarnessFound) []Diagnostic {
	needs := modelProvider(a.Model)
	for _, login := range found.Logins {
		if login.Provider != needs {
			continue
		}
		switch login.Credential {
		case CredentialMissing:
			return []Diagnostic{a.needsLogin(found.ID, found.Name, needs, len(found.Logins), "the Keychain holds no "+found.Name+" "+needs+" login")}
		case CredentialMalformed:
			refused := malformedLogin(found, login)
			refused.Severity, refused.Detail = SeverityError, refused.Detail+"; the agent's model needs it"
			return []Diagnostic{refused}
		}
	}
	if !LoggedIn(found) {
		refused := notLoggedIn(found)
		refused.Severity = SeverityError
		return []Diagnostic{refused}
	}
	var problems []Diagnostic
	for _, login := range found.Logins {
		if login.Credential == CredentialMalformed {
			warning := malformedLogin(found, login)
			warning.Detail += "; the agent is made without it, and gets it only once removed and started again"
			problems = append(problems, warning)
		}
	}
	return problems
}

// needsLogin is the error that the agent's model needs a login to provider on a harness of that many providers, which the agent lacks.
func (a Agent) needsLogin(harnessID, harnessName, provider string, providers int, detail string) Diagnostic {
	return Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonNotAuthenticated,
		Summary:  a.Named() + " has no " + provider + " login for " + harnessName + ", which its model needs",
		Detail:   detail,
		Fix:      providerLoginCommand(harnessID, provider, providers),
	}
}

// LoginProblem says what is wrong with the agent's login to provider on harness, from what the provider replied, and is nil when nothing is.
// A missing login is a problem only when the agent's model needs it.
// The container keeps the logins it was made with, so a fixed login reaches the agent only once it is removed and started again.
func (a Agent) LoginProblem(harness Harness, provider Provider, reply LoginReply, named bool) *Diagnostic {
	login := providerLoginCommand(harness.ID(), provider.ID, len(harness.Providers()))
	again := a.Named() + " keeps the logins it was made with: after logging in, remove it with " + a.RemoveCommand() + " and start it again"
	switch {
	case reply.Missing && named:
		missing := a.needsLogin(harness.ID(), harness.Name(), provider.ID, len(harness.Providers()), again)
		return &missing
	case reply.Missing, reply.Status >= 200 && reply.Status < 300:
		return nil
	case slices.Contains(provider.LoginCheck.Refused, reply.Status):
		return &Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonNotAuthenticated,
			Summary:  "The " + provider.ID + " login of " + harness.Name() + " was refused",
			Detail:   provider.ID + " answered " + strconv.Itoa(reply.Status) + "; " + again,
			Fix:      login,
		}
	}
	detail := provider.ID + " answered " + strconv.Itoa(reply.Status) + ", so the agent may still work"
	if reply.Status == 0 {
		detail = orSaid(reply.Saw) + ", so the agent may work once " + provider.ID + " can be reached"
	}
	warning := CheckFailed(harness, provider, detail)
	return &warning
}

func orSaid(saw string) string {
	if saw == "" {
		return "no answer came"
	}
	return saw
}

// GhLoginCommand logs gh in to host, which gives ng the token an agent fetches and pushes with.
func GhLoginCommand(host string) string {
	return "gh auth login --hostname " + host
}

// NoGitToken says gh gave no token for the repo's host, which an agent that clones it needs.
func NoGitToken(repo Repo) Diagnostic {
	return Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonNotAuthenticated,
		Summary:  "gh has no token for " + repo.Host() + ", which the agent needs to fetch " + repo.Name,
		Fix:      GhLoginCommand(repo.Host()),
	}
}
