package cmd

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

const wafRequestTimeout = 60 * time.Second

var (
	wafModes         = []string{"block", "monitor", "off"}
	wafSensitivities = []string{"standard", "strict"}
	wafRuleActions   = []string{"block", "allow", "skip_rules"}
)

func wafPolicyFromFlags(command *cobra.Command) (client.WAFPolicy, error) {
	mode, _ := command.Flags().GetString("mode")
	sensitivity, _ := command.Flags().GetString("sensitivity")
	if !slices.Contains(wafModes, mode) {
		return client.WAFPolicy{}, withExitCode(exitUsage, fmt.Errorf("--mode must be one of %s", strings.Join(wafModes, ", ")))
	}
	if !slices.Contains(wafSensitivities, sensitivity) {
		return client.WAFPolicy{}, withExitCode(exitUsage, fmt.Errorf("--sensitivity must be one of %s", strings.Join(wafSensitivities, ", ")))
	}
	return client.WAFPolicy{Mode: mode, Sensitivity: sensitivity}, nil
}

func registerWAFPolicyFlags(command *cobra.Command) {
	command.Flags().String("mode", "", "block (refuse attacks), monitor (log them, refuse nothing) or off (no inspection)")
	command.Flags().String("sensitivity", "standard", "standard (OWASP CRS paranoia level 1) or strict (level 2, flags more)")
	_ = command.MarkFlagRequired("mode")
}

func printWAFSettings(command *cobra.Command, settings *client.WAFSettings) error {
	if rendered, renderError := renderStructured(command, settings); rendered || renderError != nil {
		return renderError
	}
	output := command.OutOrStdout()
	own := settings.WAF.Mode + "/" + settings.WAF.Sensitivity
	if settings.Inherits {
		own = "inherits"
	}
	from := "the default"
	if settings.Effective.SourceZone != nil {
		from = *settings.Effective.SourceZone
	}
	if settings.Effective.SourceProject != nil {
		from = "project " + *settings.Effective.SourceProject
	}
	if _, writeError := fmt.Fprintf(output, "Zone: %s\nOwn policy: %s\nIn effect: %s/%s (from %s)\n", settings.ZoneName, own,
		settings.Effective.Mode, settings.Effective.Sensitivity, from); writeError != nil {
		return writeError
	}
	if len(settings.Hostnames) == 0 {
		return nil
	}
	if _, writeError := fmt.Fprintln(output, "Hostnames with their own policy:"); writeError != nil {
		return writeError
	}
	for _, hostname := range settings.Hostnames {
		if _, writeError := fmt.Fprintf(output, "  %s\t%s/%s\t(set at %s)\n", hostname.Hostname, hostname.WAF.Mode, hostname.WAF.Sensitivity, hostname.SetAtZone); writeError != nil {
			return writeError
		}
	}
	return nil
}

func wafContext(command *cobra.Command) (context.Context, context.CancelFunc) {
	return context.WithTimeout(command.Context(), wafRequestTimeout)
}

func newWAFGetCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "get <zone>",
		Short: "Show a zone's edge WAF settings",
		Long: "Show the edge WAF settings of a hosted zone: its own policy or that it inherits, the policy in effect and the zone it comes from, " +
			"and every hostname with a policy of its own. <zone> is the organisation zone or a cluster zone; 'ankra org dns zone' and 'ankra cluster domain' print them.",
		Example: "  ankra org waf get prod.acme.ankra.cc",
		Args:    cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			ctx, cancel := wafContext(command)
			defer cancel()
			settings, readError := apiClient.GetZoneWAF(ctx, args[0])
			if readError != nil {
				return fmt.Errorf("get the WAF of %s: %w", args[0], readError)
			}
			return printWAFSettings(command, settings)
		},
	}
	registerStructuredOutputFlags(command)
	return command
}

func newWAFSetCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "set <zone>",
		Short: "Give a zone its own edge WAF policy",
		Long: "Give a zone a WAF policy of its own, ending any inheritance. On the organisation zone it covers every cluster zone that inherits; " +
			"on a cluster zone it covers that cluster's hostnames. Needs an organisation admin.",
		Example: "  ankra org waf set acme.ankra.cc --mode block --sensitivity strict\n  ankra org waf set prod.acme.ankra.cc --mode monitor",
		Args:    cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			policy, policyError := wafPolicyFromFlags(command)
			if policyError != nil {
				return policyError
			}
			ctx, cancel := wafContext(command)
			defer cancel()
			settings, updateError := apiClient.UpdateZoneWAF(ctx, args[0], policy)
			if updateError != nil {
				return fmt.Errorf("set the WAF of %s: %w", args[0], updateError)
			}
			return printWAFSettings(command, settings)
		},
	}
	registerWAFPolicyFlags(command)
	registerStructuredOutputFlags(command)
	return command
}

func newWAFInheritCommand() *cobra.Command {
	command := &cobra.Command{
		Use:     "inherit <zone>",
		Short:   "Make a zone follow the zone above it",
		Long:    "Make a zone follow the nearest zone above it: a cluster zone follows the organisation zone. Its own policy is kept for a later 'set'. Needs an organisation admin.",
		Example: "  ankra org waf inherit prod.acme.ankra.cc",
		Args:    cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			ctx, cancel := wafContext(command)
			defer cancel()
			settings, inheritError := apiClient.InheritZoneWAF(ctx, args[0])
			if inheritError != nil {
				return fmt.Errorf("make %s inherit its WAF: %w", args[0], inheritError)
			}
			return printWAFSettings(command, settings)
		},
	}
	registerStructuredOutputFlags(command)
	return command
}

func newWAFHostnameCommand() *cobra.Command {
	group := &cobra.Command{Use: "hostname", Short: "Give one hostname its own edge WAF policy"}
	set := &cobra.Command{
		Use:   "set <zone> <hostname>",
		Short: "Set one hostname's own policy, which wins over every zone policy",
		Long: "Set one hostname's own WAF policy. It needs no DNS record yet and survives external-dns rewriting the hostname's records. " +
			"Prefer a rule ('ankra org waf rules add') to turn the WAF off for a hostname: a skip_rules exception keeps the rest of the protection. Needs an organisation admin.",
		Example: "  ankra org waf hostname set prod.acme.ankra.cc legacy.prod.acme.ankra.cc --mode monitor",
		Args:    cobra.ExactArgs(2),
		RunE: func(command *cobra.Command, args []string) error {
			policy, policyError := wafPolicyFromFlags(command)
			if policyError != nil {
				return policyError
			}
			ctx, cancel := wafContext(command)
			defer cancel()
			settings, setError := apiClient.SetHostnameWAF(ctx, args[0], args[1], policy)
			if setError != nil {
				return fmt.Errorf("set the WAF of %s: %w", args[1], setError)
			}
			return printWAFSettings(command, settings)
		},
	}
	registerWAFPolicyFlags(set)
	registerStructuredOutputFlags(set)
	remove := &cobra.Command{
		Use:     "remove <zone> <hostname>",
		Short:   "Remove one hostname's own policy so it follows its zones again",
		Example: "  ankra org waf hostname remove prod.acme.ankra.cc legacy.prod.acme.ankra.cc",
		Args:    cobra.ExactArgs(2),
		RunE: func(command *cobra.Command, args []string) error {
			ctx, cancel := wafContext(command)
			defer cancel()
			settings, removeError := apiClient.RemoveHostnameWAF(ctx, args[0], args[1])
			if removeError != nil {
				return fmt.Errorf("remove the WAF policy of %s: %w", args[1], removeError)
			}
			return printWAFSettings(command, settings)
		},
	}
	registerStructuredOutputFlags(remove)
	group.AddCommand(set, remove)
	return group
}

func registerWAFRuleFlags(command *cobra.Command) {
	command.Flags().String("action", "", "block (refuse), allow (forward without inspection) or skip_rules (leave --rule-id rules out of inspection)")
	command.Flags().String("hostname", "", "Apply to this one hostname at or below the zone; left out, to every hostname")
	command.Flags().String("path", "", "Match this path and everything below it, such as /sparql")
	command.Flags().StringSlice("method", nil, "Match this request method; repeat for several")
	command.Flags().StringSlice("source", nil, "Match clients in this CIDR prefix, such as 192.0.2.0/24; repeat for several")
	command.Flags().IntSlice("rule-id", nil, "For skip_rules: an OWASP Core Rule Set rule id from 911000 to 944999; repeat for several")
	command.Flags().String("description", "", "What the rule is for")
	command.Flags().Bool("disabled", false, "Store the rule without applying it")
	_ = command.MarkFlagRequired("action")
}

func wafRuleFromFlags(command *cobra.Command) (client.WAFRuleInput, error) {
	action, _ := command.Flags().GetString("action")
	if !slices.Contains(wafRuleActions, action) {
		return client.WAFRuleInput{}, withExitCode(exitUsage, fmt.Errorf("--action must be one of %s", strings.Join(wafRuleActions, ", ")))
	}
	hostname, _ := command.Flags().GetString("hostname")
	path, _ := command.Flags().GetString("path")
	methods, _ := command.Flags().GetStringSlice("method")
	sources, _ := command.Flags().GetStringSlice("source")
	ruleIDs, _ := command.Flags().GetIntSlice("rule-id")
	description, _ := command.Flags().GetString("description")
	isDisabled, _ := command.Flags().GetBool("disabled")
	if action == "skip_rules" && len(ruleIDs) == 0 {
		return client.WAFRuleInput{}, withExitCode(exitUsage, fmt.Errorf("skip_rules needs at least one --rule-id; 'ankra org waf events' shows which rules a request tripped"))
	}
	if action != "skip_rules" && len(ruleIDs) > 0 {
		return client.WAFRuleInput{}, withExitCode(exitUsage, fmt.Errorf("--rule-id is for --action skip_rules only"))
	}
	if action != "skip_rules" && path == "" && len(methods) == 0 && len(sources) == 0 {
		return client.WAFRuleInput{}, withExitCode(exitUsage, fmt.Errorf("--action %s needs --path, --method or --source; to change a whole zone or hostname use 'ankra org waf set' or 'hostname set'", action))
	}
	enabled := !isDisabled
	return client.WAFRuleInput{Action: action, Hostname: hostname, Description: description, PathPrefix: path, Methods: methods, Sources: sources, RuleIDs: ruleIDs, Enabled: &enabled}, nil
}

func describeWAFRule(rule client.WAFRule) string {
	parts := []string{rule.Action}
	if rule.Hostname != nil {
		parts = append(parts, "hostname "+*rule.Hostname)
	}
	if rule.PathPrefix != nil {
		parts = append(parts, "path "+*rule.PathPrefix)
	}
	if len(rule.Methods) > 0 {
		parts = append(parts, "methods "+strings.Join(rule.Methods, ","))
	}
	if len(rule.Sources) > 0 {
		parts = append(parts, "sources "+strings.Join(rule.Sources, ","))
	}
	if len(rule.RuleIDs) > 0 {
		identifiers := make([]string, 0, len(rule.RuleIDs))
		for _, identifier := range rule.RuleIDs {
			identifiers = append(identifiers, strconv.Itoa(identifier))
		}
		parts = append(parts, "rule ids "+strings.Join(identifiers, ","))
	}
	if !rule.Enabled {
		parts = append(parts, "disabled")
	}
	return strings.Join(parts, "; ")
}

func printWAFRule(command *cobra.Command, rule *client.WAFRule, verb string) error {
	if rendered, renderError := renderStructured(command, rule); rendered || renderError != nil {
		return renderError
	}
	_, writeError := fmt.Fprintf(command.OutOrStdout(), "Rule %s %s at %s: %s\n", rule.ID, verb, wafRuleSetAt(*rule), describeWAFRule(*rule))
	return writeError
}

// wafRuleSetAt names where a rule was set: its zone, or its project.
func wafRuleSetAt(rule client.WAFRule) string {
	if rule.ProjectID != nil {
		return "project " + *rule.ProjectID
	}
	return rule.SetAtZone
}

func printWAFRules(command *cobra.Command, rules *client.WAFRules) error {
	if rendered, renderError := renderStructured(command, rules); rendered || renderError != nil {
		return renderError
	}
	for _, rule := range rules.Rules {
		if _, writeError := fmt.Fprintf(command.OutOrStdout(), "%s\t%s\t%s\t%s\n", rule.ID, wafRuleSetAt(rule), describeWAFRule(rule), rule.Description); writeError != nil {
			return writeError
		}
	}
	return nil
}

func newWAFRulesCommand() *cobra.Command {
	group := &cobra.Command{Use: "rules", Short: "Manage edge WAF rules and exceptions",
		Long: "Rules tune the WAF without turning it off. A matching block answers 403 in every mode; otherwise a matching allow forwards the request " +
			"uninspected; the rules of every matching skip_rules are left out of inspection together. A rule set at the organisation zone reaches every cluster zone."}
	list := &cobra.Command{
		Use:     "list <zone>",
		Short:   "List the rules that apply at or below a zone: broadest zone first, then the zone's project, then the zone's own",
		Example: "  ankra org waf rules list prod.acme.ankra.cc",
		Args:    cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			ctx, cancel := wafContext(command)
			defer cancel()
			rules, listError := apiClient.ListZoneWAFRules(ctx, args[0])
			if listError != nil {
				return fmt.Errorf("list the WAF rules of %s: %w", args[0], listError)
			}
			return printWAFRules(command, rules)
		},
	}
	registerStructuredOutputFlags(list)
	add := &cobra.Command{
		Use:   "add <zone>",
		Short: "Add a rule or exception at a zone",
		Example: "  # A SPARQL endpoint: its query functions read as SQL injection\n" +
			"  ankra org waf rules add prod.acme.ankra.cc --action skip_rules --hostname sparql.prod.acme.ankra.cc --path /sparql \\\n" +
			"    --rule-id 920420 --rule-id 933160 --rule-id 942100 --rule-id 942151 --description \"SPARQL query functions\"\n" +
			"  ankra org waf rules add acme.ankra.cc --action block --path /wp-admin",
		Args: cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			input, inputError := wafRuleFromFlags(command)
			if inputError != nil {
				return inputError
			}
			ctx, cancel := wafContext(command)
			defer cancel()
			rule, createError := apiClient.CreateZoneWAFRule(ctx, args[0], input)
			if createError != nil {
				return fmt.Errorf("add the WAF rule at %s: %w", args[0], createError)
			}
			return printWAFRule(command, rule, "added")
		},
	}
	registerWAFRuleFlags(add)
	registerStructuredOutputFlags(add)
	update := &cobra.Command{
		Use:     "update <zone> <rule-id>",
		Short:   "Replace a rule set at a zone; a flag left out takes its default",
		Example: "  ankra org waf rules update prod.acme.ankra.cc 0b7c4d41-5f6a-4b8c-9d0e-1f2a3b4c5d6e --action block --path /wp-admin --disabled",
		Args:    cobra.ExactArgs(2),
		RunE: func(command *cobra.Command, args []string) error {
			input, inputError := wafRuleFromFlags(command)
			if inputError != nil {
				return inputError
			}
			ctx, cancel := wafContext(command)
			defer cancel()
			rule, updateError := apiClient.UpdateZoneWAFRule(ctx, args[0], args[1], input)
			if updateError != nil {
				return fmt.Errorf("update WAF rule %s: %w", args[1], updateError)
			}
			return printWAFRule(command, rule, "updated")
		},
	}
	registerWAFRuleFlags(update)
	registerStructuredOutputFlags(update)
	remove := &cobra.Command{
		Use:     "delete <zone> <rule-id>",
		Short:   "Delete a rule set at a zone",
		Example: "  ankra org waf rules delete prod.acme.ankra.cc 0b7c4d41-5f6a-4b8c-9d0e-1f2a3b4c5d6e",
		Args:    cobra.ExactArgs(2),
		RunE: func(command *cobra.Command, args []string) error {
			ctx, cancel := wafContext(command)
			defer cancel()
			if deleteError := apiClient.DeleteZoneWAFRule(ctx, args[0], args[1]); deleteError != nil {
				return fmt.Errorf("delete WAF rule %s: %w", args[1], deleteError)
			}
			_, writeError := fmt.Fprintf(command.OutOrStdout(), "Rule %s deleted.\n", args[1])
			return writeError
		},
	}
	group.AddCommand(list, add, update, remove)
	return group
}

func newWAFEventsCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "events <zone>",
		Short: "Show what the edge WAF blocked and detected, newest first",
		Long: "Show the last seven days of what the edge WAF blocked (and, in monitor mode, detected) for hostnames at or below a zone. " +
			"The rule ids are what a skip_rules exception takes: run the hostname in monitor mode, read what legitimate traffic trips, and skip exactly that on exactly that path. " +
			"The path is shown without its query; no header, cookie or body is ever recorded.",
		Example: "  ankra org waf events prod.acme.ankra.cc --hostname sparql.prod.acme.ankra.cc",
		Args:    cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			hostname, _ := command.Flags().GetString("hostname")
			cursor, _ := command.Flags().GetString("cursor")
			limit, _ := command.Flags().GetInt("limit")
			if limit < 1 || limit > 200 {
				return withExitCode(exitUsage, fmt.Errorf("--limit must be between 1 and 200"))
			}
			ctx, cancel := wafContext(command)
			defer cancel()
			page, listError := apiClient.ListZoneWAFEvents(ctx, args[0], client.WAFEventQuery{Hostname: hostname, Cursor: cursor, Limit: limit})
			if listError != nil {
				return fmt.Errorf("list the WAF events of %s: %w", args[0], listError)
			}
			if rendered, renderError := renderStructured(command, page); rendered || renderError != nil {
				return renderError
			}
			output := command.OutOrStdout()
			for _, event := range page.Events {
				detail := event.Reason
				if event.CustomRuleID != nil {
					detail = "rule " + *event.CustomRuleID
				} else if len(event.RuleIDs) > 0 {
					identifiers := make([]string, 0, len(event.RuleIDs))
					for _, identifier := range event.RuleIDs {
						identifiers = append(identifiers, strconv.Itoa(identifier))
					}
					detail = "rule ids " + strings.Join(identifiers, ",")
				}
				if _, writeError := fmt.Fprintf(output, "%s\t%s\t%s %s%s\t%s\t%s\tx%d\n", event.OccurredAt.Local().Format(time.DateTime), event.Outcome,
					event.Method, event.Hostname, event.Path, event.ClientAddress, detail, event.Count); writeError != nil {
					return writeError
				}
			}
			if page.NextCursor != nil {
				_, writeError := fmt.Fprintf(output, "More: --cursor %s\n", *page.NextCursor)
				return writeError
			}
			return nil
		},
	}
	command.Flags().String("hostname", "", "Only this hostname")
	command.Flags().String("cursor", "", "Continue from the cursor a previous page printed")
	command.Flags().Int("limit", 50, "Events per page, 1 to 200")
	registerStructuredOutputFlags(command)
	return command
}

var wafHistoryActionWords = map[string]string{
	"zone_set":         "zone set",
	"zone_inherit":     "zone inherits",
	"hostname_set":     "hostname set",
	"hostname_removed": "hostname removed",
	"rule_added":       "rule added",
	"rule_changed":     "rule changed",
	"rule_removed":     "rule removed",
}

func wafHistoryActionWord(action string) string {
	if word, isKnown := wafHistoryActionWords[action]; isKnown {
		return word
	}
	return action
}

func wafHistoryActorWord(actor client.WAFHistoryActor) string {
	if actor.Name != nil && strings.TrimSpace(*actor.Name) != "" {
		return *actor.Name
	}
	if actor.Email != nil && strings.TrimSpace(*actor.Email) != "" {
		return *actor.Email
	}
	switch actor.Kind {
	case "ankra":
		return "Ankra"
	case "platform_user":
		return "a member"
	case "cloud_user":
		return "an Ankra Cloud user"
	}
	return "unknown"
}

func wafHistorySubject(entry client.WAFHistoryEntry) string {
	if entry.Rule != nil {
		if entry.Rule.Summary != "" {
			return entry.Rule.Summary
		}
		return "rule " + entry.Rule.ID
	}
	if entry.Hostname != nil && *entry.Hostname != "" {
		return *entry.Hostname
	}
	return "zone"
}

func wafHistoryStateWord(state *client.WAFHistoryState, absent string) string {
	if state == nil {
		return absent
	}
	if state.Action == "" {
		return state.Mode + "/" + state.Sensitivity
	}
	parts := []string{state.Action}
	if state.PathPrefix != nil && *state.PathPrefix != "" {
		parts = append(parts, *state.PathPrefix)
	}
	if len(state.Methods) > 0 {
		parts = append(parts, strings.Join(state.Methods, ","))
	}
	if len(state.Sources) > 0 {
		parts = append(parts, "from "+strings.Join(state.Sources, ","))
	}
	if len(state.RuleIDs) > 0 {
		identifiers := make([]string, 0, len(state.RuleIDs))
		for _, identifier := range state.RuleIDs {
			identifiers = append(identifiers, strconv.Itoa(identifier))
		}
		parts = append(parts, "rule ids "+strings.Join(identifiers, ","))
	}
	if state.Enabled != nil && !*state.Enabled {
		parts = append(parts, "disabled")
	}
	return strings.Join(parts, " ")
}

// wafHistoryAbsentWords are the sides an action may leave without a state, and the word for that: a rule that did
// not exist before it was added, a hostname that had no policy of its own, a policy or rule that is gone. Any other
// missing side is an entry too old to say, which reads "unknown" rather than a "none" that may not be true.
var wafHistoryAbsentWords = map[string][2]string{
	"zone_inherit":     {"", "inherited"},
	"hostname_set":     {"none", ""},
	"hostname_removed": {"", "inherited"},
	"rule_added":       {"none", ""},
	"rule_removed":     {"", "none"},
}

func wafHistoryChange(entry client.WAFHistoryEntry) string {
	if entry.Before == nil && entry.After == nil && entry.Action != "zone_inherit" && entry.Action != "hostname_removed" {
		return "-"
	}
	words := wafHistoryAbsentWords[entry.Action]
	for index, word := range words {
		if word == "" {
			words[index] = "unknown"
		}
	}
	return wafHistoryStateWord(entry.Before, words[0]) + " -> " + wafHistoryStateWord(entry.After, words[1])
}

func newWAFHistoryCommand() *cobra.Command {
	command := &cobra.Command{
		Use:   "history <zone>",
		Short: "Show who changed a zone's edge WAF and when, newest first",
		Long: "Show the changes to a zone's edge WAF, newest first: the zone's own policy or its inheriting, a hostname's own policy, and rules and exceptions added, changed or removed, " +
			"each with who made it (a member of your organisation, an Ankra Cloud user, or Ankra) and the setting before and after.",
		Example: "  ankra org waf history prod.acme.ankra.cc --limit 20",
		Args:    cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			cursor, _ := command.Flags().GetString("cursor")
			limit, _ := command.Flags().GetInt("limit")
			if limit < 1 || limit > 200 {
				return withExitCode(exitUsage, fmt.Errorf("--limit must be between 1 and 200"))
			}
			ctx, cancel := wafContext(command)
			defer cancel()
			page, listError := apiClient.ListZoneWAFHistory(ctx, args[0], client.WAFHistoryQuery{Cursor: cursor, Limit: limit})
			if listError != nil {
				return fmt.Errorf("list the WAF history of %s: %w", args[0], listError)
			}
			if rendered, renderError := renderStructured(command, page); rendered || renderError != nil {
				return renderError
			}
			output := command.OutOrStdout()
			if len(page.Entries) == 0 {
				_, writeError := fmt.Fprintf(output, "No changes to the edge WAF of %s.\n", args[0])
				return writeError
			}
			table := tabwriter.NewWriter(output, 0, 0, 2, ' ', 0)
			if _, writeError := fmt.Fprintln(table, "WHEN\tWHO\tACTION\tSUBJECT\tCHANGE"); writeError != nil {
				return writeError
			}
			for _, entry := range page.Entries {
				if _, writeError := fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\n", entry.OccurredAt.Local().Format(time.DateTime), wafHistoryActorWord(entry.Actor),
					wafHistoryActionWord(entry.Action), wafHistorySubject(entry), wafHistoryChange(entry)); writeError != nil {
					return writeError
				}
			}
			if flushError := table.Flush(); flushError != nil {
				return flushError
			}
			if page.NextCursor != nil {
				_, writeError := fmt.Fprintf(output, "More: --cursor %s\n", *page.NextCursor)
				return writeError
			}
			return nil
		},
	}
	command.Flags().String("cursor", "", "Continue from the cursor a previous page printed")
	command.Flags().Int("limit", 50, "Changes per page, 1 to 200")
	registerStructuredOutputFlags(command)
	return command
}

func init() {
	group := &cobra.Command{
		Use:   "waf",
		Short: "Manage the edge WAF of your ankra.cc and hosted DNS zones",
		Long: "Manage the edge WAF in front of your proxied hostnames: the policy for the organisation zone, each cluster zone and single hostnames " +
			"(the most specific wins), a policy and rules per project, rules and exceptions, the review log of what it blocked, and the history of who changed it.",
	}
	group.AddCommand(newWAFGetCommand(), newWAFSetCommand(), newWAFInheritCommand(), newWAFHostnameCommand(), newWAFRulesCommand(), newWAFEventsCommand(),
		newWAFHistoryCommand(), newWAFProjectCommand())
	orgCmd.AddCommand(group)
}
