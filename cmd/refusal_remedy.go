package cmd

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"

	"ankra/internal/client"
)

// The platform answers a refusal as a sentence and, beside it, as data: what
// was refused and what gets past it. Cobra prints the sentence as the
// command's error; this file is the one place the remedy becomes an `ankra`
// command, built from the structured fields rather than read out of the
// prose.

// unknownCredentialPlaceholder stands where the platform could not tell which
// credential the change ran on. Leaving the flag out instead would raise the
// limits of the organisation's built-in account.
const unknownCredentialPlaceholder = "<credential id>"

// printRefusalRemedies writes the remedies of an error that carries a
// structured refusal; any other error prints nothing.
func printRefusalRemedies(out io.Writer, err error) {
	var refused *client.UnexpectedResponseError
	if !errors.As(err, &refused) || refused.Refusal == nil {
		return
	}
	for _, line := range refusalRemedyLines(refused.Refusal, err.Error()) {
		_, _ = fmt.Fprintln(out, line)
	}
}

// refusalRemedyLines is what to print after printed, the sentence already on
// the terminal: one line per remedy, the refusal's own first. A remedy the
// sentence already states is left out, so no command is shown twice. The
// platform's `detail` words every quota request of the refusal in full, so a
// sentence that has one is left to say them all.
func refusalRemedyLines(refused *client.Refusal, printed string) []string {
	var lines []string
	seen := printed
	isQuotaRequestPrinted := strings.Contains(printed, managedQuotaTree.path+" request")
	for _, refusal := range append([]client.Refusal{*refused}, refused.Additional...) {
		stated, line := refusalRemedyLine(refusal.Remedy)
		if stated == "" || isStatedIn(seen, stated) {
			continue
		}
		if isQuotaRequestPrinted && refusal.Remedy.Kind == client.RemedyRequestQuota {
			continue
		}
		seen += "\n" + stated
		lines = append(lines, line)
	}
	return lines
}

// isStatedIn reports whether text carries stated whole: `train add 12` does not
// state `train add 1`, and a command with one more flag is another command.
func isStatedIn(text string, stated string) bool {
	for {
		_, rest, isFound := strings.Cut(text, stated)
		if !isFound {
			return false
		}
		next, _ := utf8.DecodeRuneInString(rest)
		isCutShort := unicode.IsLetter(next) || unicode.IsDigit(next) || strings.HasPrefix(rest, " --")
		if rest == "" || !isCutShort {
			return true
		}
		text = rest
	}
}

// refusalRemedyLine words one remedy. stated is the part that must not be
// repeated when it was already printed (the command, the page, the
// instruction), line the whole line. Both are "" for a remedy with nothing to
// run or open, and for a kind this CLI does not know: the sentence stands.
func refusalRemedyLine(remedy client.RefusalRemedy) (stated string, line string) {
	switch remedy.Kind {
	case client.RemedyRequestQuota:
		if command := quotaRequestCommand(remedy); command != "" {
			line := "Request a higher limit with: " + command
			if strings.Contains(command, unknownCredentialPlaceholder) {
				line += "\nAnkra could not tell which Ankra Cloud credential this is about. Put its id in --credential-id: " +
					"without it the request raises the limits of the organisation's built-in account."
			}
			return command, line
		}
		if remedy.Target != nil && remedy.Target.URL != "" && !strings.Contains(remedy.Instruction, remedy.Target.URL) {
			return firstNonEmptyString(remedy.Instruction, remedy.Target.URL),
				strings.TrimSpace(remedy.Instruction + " " + remedy.Target.URL)
		}
		return remedy.Instruction, remedy.Instruction
	case client.RemedyUseMergeTrain:
		if remedy.Target == nil || remedy.Target.PullRequestNumber <= 0 {
			return "", ""
		}
		command := fmt.Sprintf("ankra pipeline train add %d", remedy.Target.PullRequestNumber)
		return command, "Add it to the merge train, from a checkout of the repository: " + command
	case client.RemedyFixInput:
		if remedy.Target != nil && remedy.Target.URL != "" {
			return remedy.Target.URL, "Fix it at: " + remedy.Target.URL
		}
		return remedy.Instruction, remedy.Instruction
	case client.RemedyGrantPermission:
		if remedy.RequiredPermission != "" {
			return remedy.RequiredPermission, fmt.Sprintf(
				"This needs the %s permission: ask an organisation admin for it.", remedy.RequiredPermission)
		}
		return remedy.Instruction, remedy.Instruction
	case client.RemedyChangePlan, client.RemedyFreeCapacity, client.RemedyWait:
		return remedy.Instruction, remedy.Instruction
	default:
		return "", ""
	}
}

// quotaRequestCommand is the `ankra cluster managed quota request` that asks
// for the remedy's limits on the account it names. "" when the remedy names
// no limits (the limit is raised at the provider), or names one the command
// has no flag for: a command asking for part of what is needed would be
// followed by the same refusal.
func quotaRequestCommand(remedy client.RefusalRemedy) string {
	if remedy.Target == nil || len(remedy.Target.Limits) == 0 {
		return ""
	}
	command := managedQuotaTree.path + " request"
	switch remedy.CredentialSource {
	case client.RefusalCredentialBuiltIn, "":
	case client.RefusalCredentialStored:
		command += " --credential-id " + credentialArgument(remedy.CredentialID)
	default:
		command += " --credential-id " + unknownCredentialPlaceholder
	}
	written := 0
	for _, requestFlag := range ankraCloudQuotaRequestFlags {
		limit, isRequested := remedy.Target.Limits[requestFlag.quotaName]
		if !isRequested {
			continue
		}
		multiplier := int64(requestFlag.multiplier)
		command += fmt.Sprintf(" --%s %d", requestFlag.flag, (limit+multiplier-1)/multiplier)
		written++
	}
	if written != len(remedy.Target.Limits) {
		return ""
	}
	return command
}

// credentialArgument is the id as a shell word, or the placeholder when the
// platform named a stored credential without its id.
func credentialArgument(credentialID string) string {
	if credentialID == "" {
		return unknownCredentialPlaceholder
	}
	return shellWordOrQuoted(credentialID)
}
