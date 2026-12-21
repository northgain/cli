package ng

// agentsGroup heads the checks of the kind files, and names the one check that stands for them all when ng could not look.
const agentsGroup = "Agents"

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

func checkKindFile(file ShippedFile) Check {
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
	case file.State == ShippedMissing:
		check.State = CheckMissing
		check.Diagnostic = Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonNotFound,
			Summary:  "ng has no " + file.Name,
			Detail:   file.Path + ": not found",
			Fix:      "ng setup",
		}
	case file.State == ShippedOutdated:
		check.State = CheckOutdated
		check.Diagnostic = Diagnostic{
			Severity: SeverityError,
			Reason:   ReasonOutdated,
			Summary:  file.Name + " is from an older ng",
			Detail:   file.Path + ": ng ships a newer one, and this one was never edited",
			Fix:      "ng setup",
		}
	case file.Applied == WriteShippedFile:
		check.Wrote = file.Path
	case file.Applied == UpdateShippedFile:
		check.Updated = file.Path
	}
	return check
}
