package cmd

import (
	"fmt"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

func printProjectWAFSettings(command *cobra.Command, project string, settings *client.ProjectWAFSettings) error {
	if rendered, renderError := renderStructured(command, settings); rendered || renderError != nil {
		return renderError
	}
	policy := "none; its zones follow the zones above them"
	if settings.WAF != nil {
		policy = settings.WAF.Mode + "/" + settings.WAF.Sensitivity
	}
	_, writeError := fmt.Fprintf(command.OutOrStdout(), "Project: %s (%s)\nPolicy: %s\n", project, settings.ProjectID, policy)
	return writeError
}

func newWAFProjectRulesCommand() *cobra.Command {
	group := &cobra.Command{Use: "rules", Short: "Manage the edge WAF rules of a project",
		Long: "A project rule applies to every hostname of every zone of the project, or one hostname with --hostname. It is matched after the rules of the zones " +
			"above and before the zone's own, and a matching block still wins."}
	list := &cobra.Command{
		Use:     "list <project>",
		Short:   "List the rules set at a project, oldest first",
		Example: "  ankra org waf project rules list payments",
		Args:    cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			ctx, cancel := wafContext(command)
			defer cancel()
			rules, listError := apiClient.ListProjectWAFRules(ctx, args[0])
			if listError != nil {
				return fmt.Errorf("list the WAF rules of project %s: %w", args[0], listError)
			}
			return printWAFRules(command, rules)
		},
	}
	registerStructuredOutputFlags(list)
	add := &cobra.Command{
		Use:     "add <project>",
		Short:   "Add a rule or exception for every zone of a project",
		Example: "  ankra org waf project rules add payments --action block --path /wp-admin",
		Args:    cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			input, inputError := wafRuleFromFlags(command)
			if inputError != nil {
				return inputError
			}
			ctx, cancel := wafContext(command)
			defer cancel()
			rule, createError := apiClient.CreateProjectWAFRule(ctx, args[0], input)
			if createError != nil {
				return fmt.Errorf("add the WAF rule at project %s: %w", args[0], createError)
			}
			return printWAFRule(command, rule, "added")
		},
	}
	registerProjectWAFRuleFlags(add)
	update := &cobra.Command{
		Use:     "update <project> <rule-id>",
		Short:   "Replace a rule set at a project; a flag left out takes its default",
		Example: "  ankra org waf project rules update payments 0b7c4d41-5f6a-4b8c-9d0e-1f2a3b4c5d6e --action block --path /wp-admin --disabled",
		Args:    cobra.ExactArgs(2),
		RunE: func(command *cobra.Command, args []string) error {
			input, inputError := wafRuleFromFlags(command)
			if inputError != nil {
				return inputError
			}
			ctx, cancel := wafContext(command)
			defer cancel()
			rule, updateError := apiClient.UpdateProjectWAFRule(ctx, args[0], args[1], input)
			if updateError != nil {
				return fmt.Errorf("update WAF rule %s of project %s: %w", args[1], args[0], updateError)
			}
			return printWAFRule(command, rule, "updated")
		},
	}
	registerProjectWAFRuleFlags(update)
	remove := &cobra.Command{
		Use:     "delete <project> <rule-id>",
		Short:   "Delete a rule set at a project",
		Example: "  ankra org waf project rules delete payments 0b7c4d41-5f6a-4b8c-9d0e-1f2a3b4c5d6e",
		Args:    cobra.ExactArgs(2),
		RunE: func(command *cobra.Command, args []string) error {
			ctx, cancel := wafContext(command)
			defer cancel()
			if deleteError := apiClient.DeleteProjectWAFRule(ctx, args[0], args[1]); deleteError != nil {
				return fmt.Errorf("delete WAF rule %s of project %s: %w", args[1], args[0], deleteError)
			}
			_, writeError := fmt.Fprintf(command.OutOrStdout(), "Rule %s deleted.\n", args[1])
			return writeError
		},
	}
	group.AddCommand(list, add, update, remove)
	return group
}

func registerProjectWAFRuleFlags(command *cobra.Command) {
	registerWAFRuleFlags(command)
	command.Flags().Lookup("hostname").Usage = "Apply to this one hostname of the project's zones; left out, to every hostname of every zone of the project"
	registerStructuredOutputFlags(command)
}

func newWAFProjectCommand() *cobra.Command {
	group := &cobra.Command{
		Use:   "project",
		Short: "Set the edge WAF policy and rules of a project",
		Long: "A project's policy covers every zone of the project without a policy of its own, ahead of the organisation zone. " +
			"The most specific setting wins: a hostname's own policy, then the zone's own, then the project's, then the organisation zone's, then block/standard. " +
			"<project> is a project's id or slug; 'ankra project list' prints them.",
	}
	get := &cobra.Command{
		Use:     "get <project>",
		Short:   "Show a project's edge WAF policy",
		Example: "  ankra org waf project get payments",
		Args:    cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			ctx, cancel := wafContext(command)
			defer cancel()
			settings, readError := apiClient.GetProjectWAF(ctx, args[0])
			if readError != nil {
				return fmt.Errorf("get the WAF of project %s: %w", args[0], readError)
			}
			return printProjectWAFSettings(command, args[0], settings)
		},
	}
	registerStructuredOutputFlags(get)
	set := &cobra.Command{
		Use:     "set <project>",
		Short:   "Give a project an edge WAF policy for every zone of the project without its own",
		Long:    "Give a project a WAF policy. Every zone of the project without a policy of its own follows it; a zone's or a hostname's own policy still wins. Needs an organisation admin.",
		Example: "  ankra org waf project set payments --mode block --sensitivity strict",
		Args:    cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			policy, policyError := wafPolicyFromFlags(command)
			if policyError != nil {
				return policyError
			}
			ctx, cancel := wafContext(command)
			defer cancel()
			settings, setError := apiClient.SetProjectWAF(ctx, args[0], policy)
			if setError != nil {
				return fmt.Errorf("set the WAF of project %s: %w", args[0], setError)
			}
			return printProjectWAFSettings(command, args[0], settings)
		},
	}
	registerWAFPolicyFlags(set)
	registerStructuredOutputFlags(set)
	inherit := &cobra.Command{
		Use:     "inherit <project>",
		Short:   "Drop a project's policy so its zones follow the zones above them",
		Long:    "Drop a project's WAF policy: its zones without a policy of their own follow the organisation zone again. The project's rules are kept. Needs an organisation admin.",
		Example: "  ankra org waf project inherit payments",
		Args:    cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, args []string) error {
			ctx, cancel := wafContext(command)
			defer cancel()
			settings, inheritError := apiClient.InheritProjectWAF(ctx, args[0])
			if inheritError != nil {
				return fmt.Errorf("drop the WAF policy of project %s: %w", args[0], inheritError)
			}
			return printProjectWAFSettings(command, args[0], settings)
		},
	}
	registerStructuredOutputFlags(inherit)
	group.AddCommand(get, set, inherit, newWAFProjectRulesCommand())
	return group
}
