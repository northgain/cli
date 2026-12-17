package ng

// agentsGroup heads the checks of the kind files, and names the one check that stands for them all when ng could not look.
const agentsGroup = "Agents"

// KindFileState is how a kind's file on this Mac compares to the one ng ships.
type KindFileState string

// The states a kind's file can be in. The zero value is KindFileMissing.
const (
	KindFileMissing KindFileState = ""
	KindFileCurrent KindFileState = "current"
	// KindFileOutdated means the file is one an older ng shipped, and the user never edited it.
	KindFileOutdated KindFileState = "outdated"
	// KindFileEdited means the user changed the file, so it is theirs and ng leaves it alone.
	KindFileEdited KindFileState = "edited"
)

// KindFile is one file of an agent kind, such as the worker's prompt.
type KindFile struct {
	// Name is the file under the agents directory, written with slashes, such as worker/prompt.md.
	Name  string
	Path  string
	State KindFileState
	// Problem says why ng cannot use the file, and is empty when it can.
	Problem string
	// Applied is what this run did to the file, and is empty when it did nothing.
	Applied SetupAction
}

// Action is what setup does to the file by itself: it writes a missing one and updates an outdated one.
// A file the user edited, or one ng cannot use, is left alone.
func (k KindFile) Action() (action SetupAction, needed bool) {
	switch {
	case k.Problem != "":
		return "", false
	case k.State == KindFileMissing:
		return WriteKindFile, true
	case k.State == KindFileOutdated:
		return UpdateKindFile, true
	}
	return "", false
}

func checkKindFiles(found SetupSnapshot) []Check {
	if found.KindsProblem != "" {
		return []Check{{Name: agentsGroup, State: CheckBroken, Diagnostic: Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonCheckFailed,
			Summary:  "ng could not check the files of its agent kinds",
			Detail:   found.KindsProblem,
		}}}
	}
	checks := make([]Check, 0, len(found.KindFiles))
	for _, file := range found.KindFiles {
		check := checkKindFile(file)
		check.Group = agentsGroup
		checks = append(checks, check)
	}
	return checks
}

func checkKindFile(file KindFile) Check {
	check := Check{Name: file.Name, State: CheckOK}
	switch {
	case file.Problem != "":
		check.State = CheckBroken
		check.Diagnostic = Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonUnusable,
			Summary:  "ng cannot use " + file.Name,
			Detail:   file.Problem,
		}
	case file.State == KindFileMissing:
		check.State = CheckMissing
		check.Diagnostic = Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonNotFound,
			Summary:  "ng has no " + file.Name,
			Detail:   file.Path + ": not found",
			Fix:      "ng setup",
		}
	case file.State == KindFileOutdated:
		check.State = CheckOutdated
		check.Diagnostic = Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonOutdated,
			Summary:  file.Name + " is from an older ng",
			Detail:   file.Path + ": ng ships a newer one, and this one was never edited",
			Fix:      "ng setup",
		}
	case file.Applied == WriteKindFile:
		check.Wrote = file.Path
	case file.Applied == UpdateKindFile:
		check.Updated = file.Path
	}
	return check
}
