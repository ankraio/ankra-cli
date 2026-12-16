package cmd

// Quota and capacity of the provider accounts Ankra builds clusters on
// (ankra-ujbj6s.9):
//
//	ankra credentials <provider> quotas <credential>
//	ankra credentials <provider> capacity <credential>
//	ankra cluster quotas <cluster>
//
// The platform has served these reports for every provider it reads limits
// for, but the CLI read quota only for Ankra Cloud, so an OVHcloud instance
// limit, a DigitalOcean Droplet limit or an UpCloud core limit surfaced only
// when a create or a scale failed on it. The provider set is the platform's
// (client.QuotaProviders); AWS has no quota report yet and says so instead
// of failing on an unknown command.

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

// quotaProviderLabels names each provider the quota commands serve the way
// prose does.
var quotaProviderLabels = map[string]string{
	"hetzner":      "Hetzner",
	"ovh":          "OVHcloud",
	"upcloud":      "UpCloud",
	"digitalocean": "DigitalOcean",
	"scaleway":     "Scaleway",
	"proxmox":      "Proxmox VE",
	"morpheus":     "HPE Morpheus",
	"azure":        "Azure",
	"ankracloud":   "Ankra Cloud",
	"aws":          "AWS",
}

func quotaProviderLabel(provider string) string {
	if label, known := quotaProviderLabels[provider]; known {
		return label
	}
	return provider
}

// awsQuotaConsoleURL is where an AWS account's EC2 limits are read and raised.
const awsQuotaConsoleURL = "https://console.aws.amazon.com/servicequotas/home/services/ec2/quotas"

// errAWSQuotaUnsupported is the answer for an AWS credential or cluster: the
// platform reads no AWS limits yet, so there is nothing to show, and the
// place to look instead is named. A wrong target, so exit 2.
var errAWSQuotaUnsupported = withExitCode(exitUsage, errors.New(
	"AWS quotas are not reported by Ankra yet: read the account's EC2 limits, and ask for higher ones, in AWS Service Quotas ("+
		awsQuotaConsoleURL+")"))

// quotaClusterKinds are the cluster kinds `ankra cluster quotas` reads: every
// provider with a credential quota report, and Ankra Cloud, whose cluster
// route reads its account quota.
var quotaClusterKinds = map[string]bool{
	"hetzner": true, "ovh": true, "upcloud": true, "digitalocean": true, "scaleway": true,
	"proxmox": true, "morpheus": true, "ankracloud": true,
}

const quotaClusterKindsSentence = "Hetzner, OVHcloud, UpCloud, DigitalOcean, Scaleway, Ankra Cloud, Proxmox VE and HPE Morpheus"

// resolveProviderCredentialID answers the id of the provider's credential
// named reference: a UUID as given, else the one credential of that provider
// with that name.
func resolveProviderCredentialID(provider, reference string) (string, error) {
	reference = strings.TrimSpace(reference)
	if reference == "" {
		return "", withExitCode(exitUsage, errors.New("name the credential by id or name"))
	}
	if looksLikeUUID(reference) {
		return reference, nil
	}
	credentials, listError := apiClient.ListCredentials(&provider)
	if listError != nil {
		return "", fmt.Errorf("looking up credential %q: %w", reference, listError)
	}
	matched := []string{}
	for _, credential := range credentials {
		if credential.Name == reference && strings.EqualFold(credential.Provider, provider) {
			matched = append(matched, credential.ID)
		}
	}
	switch len(matched) {
	case 1:
		return matched[0], nil
	case 0:
		return "", withExitCode(exitNotFound, fmt.Errorf(
			"no %s credential is named %q; list them with `ankra credentials %s list`",
			quotaProviderLabel(provider), reference, provider))
	default:
		return "", withExitCode(exitUsage, fmt.Errorf(
			"%d %s credentials are named %q; pass the credential id instead", len(matched), quotaProviderLabel(provider), reference))
	}
}

// providerQuotaError explains a failed quota or capacity read. A 404 is a
// credential or cluster the organisation does not hold (or one in another
// project), with the platform's own sentence; anything else keeps it too.
func providerQuotaError(action string, readError error) error {
	var unexpected *client.UnexpectedResponseError
	if errors.As(readError, &unexpected) && unexpected.StatusCode == http.StatusNotFound {
		return withExitCode(exitNotFound, fmt.Errorf("%s: %w", action, readError))
	}
	return fmt.Errorf("%s: %w", action, readError)
}

// newCredentialQuotasCmd builds `ankra credentials <provider> quotas`.
func newCredentialQuotasCmd(provider string) *cobra.Command {
	label := quotaProviderLabel(provider)
	return &cobra.Command{
		Use:   "quotas <credential>",
		Short: fmt.Sprintf("Show the limits, usage and headroom of the %s account a credential reaches", label),
		Long: fmt.Sprintf("Show each limit of the %s account the credential reaches, what the account already holds, "+
			"and what is left, so a create or a scale that would not fit is seen before it fails. A limit the provider "+
			"does not report is shown as unknown, which is not a limit of zero; a figure the provider did not report "+
			"is unknown too.\n\n"+
			"The report ends with how %s limits are raised. Name the credential by id or by name "+
			"(see `ankra credentials %s list`). Reading it needs credentials.read.", label, label, provider),
		Example: fmt.Sprintf("  ankra credentials %s quotas <credential-id>\n  ankra credentials %s quotas <credential-name> -o json",
			provider, provider),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
				return formatError
			}
			credentialID, resolveError := resolveProviderCredentialID(provider, args[0])
			if resolveError != nil {
				return resolveError
			}
			report, readError := apiClient.GetCredentialQuotas(provider, credentialID)
			if readError != nil {
				return providerQuotaError(fmt.Sprintf("reading the %s quota of credential %s", label, args[0]), readError)
			}
			if handled, renderError := renderStructured(cmd, report); renderError != nil || handled {
				return renderError
			}
			printClusterQuotaReport(cmd.OutOrStdout(), report)
			return nil
		},
	}
}

// newCredentialCapacityCmd builds `ankra credentials <provider> capacity`.
func newCredentialCapacityCmd(provider string) *cobra.Command {
	label := quotaProviderLabel(provider)
	return &cobra.Command{
		Use:   "capacity <credential>",
		Short: fmt.Sprintf("Show the %s account's own capacity report for a credential", label),
		Long: fmt.Sprintf("Show the capacity report the platform reads from %s for the account the credential "+
			"reaches, in the provider's own terms: what `ankra credentials %s quotas` is built from, with every "+
			"figure the provider gave. It prints as YAML, or as JSON with -o json. A figure the provider did not "+
			"report is null.", label, provider),
		Example: fmt.Sprintf("  ankra credentials %s capacity <credential-id>\n  ankra credentials %s capacity <credential-name> -o json",
			provider, provider),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			format, formatError := structuredFormatFromFlags(cmd)
			if formatError != nil {
				return formatError
			}
			credentialID, resolveError := resolveProviderCredentialID(provider, args[0])
			if resolveError != nil {
				return resolveError
			}
			capacity, readError := apiClient.GetCredentialCapacity(provider, credentialID)
			if readError != nil {
				return providerQuotaError(fmt.Sprintf("reading the %s capacity of credential %s", label, args[0]), readError)
			}
			// The report is the provider's own shape, so the readable form
			// is the document itself, as YAML.
			if format == outputDefault {
				format = outputYAML
			}
			_, encodeError := encodeStructuredCounting(cmd.OutOrStdout(), format, capacity, cmd.ErrOrStderr())
			return encodeError
		},
	}
}

// awsCredentialQuotasCmd answers `ankra credentials aws quotas` with where
// to look instead: the platform has no AWS quota report yet.
var awsCredentialQuotasCmd = &cobra.Command{
	Use:   "quotas [credential]",
	Short: "AWS quotas are not reported by Ankra yet; this says where to read them",
	Long: "Ankra does not report AWS quotas yet. Read the account's EC2 limits, and ask for higher ones, in AWS " +
		"Service Quotas (" + awsQuotaConsoleURL + "). The command exits 2. It takes the credential the other " +
		"providers' quotas commands take, so a script that loops over credentials gets this answer instead of a " +
		"usage error, and reads nothing for it.",
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return errAWSQuotaUnsupported
	},
}

// ankraCloudCredentialQuotasCmd reads the Ankra Cloud account quota, for the
// built-in credential or a stored one. Ankra Cloud has no per-credential
// quota route; the account route takes the credential as a parameter.
var ankraCloudCredentialQuotasCmd = &cobra.Command{
	Use:   "quotas [credential]",
	Short: "Show the limits, usage and headroom of the Ankra Cloud account",
	Long: "Show each limit of the Ankra Cloud account, what the account already holds, and what is left: servers, " +
		"cores, memory, storage, floating IPs, private networks and routers. Without a credential it is the account of " +
		"the organisation's built-in Ankra Cloud credential; name a stored one by id or by name to read its account.\n\n" +
		"Ask for higher limits with `ankra cluster ankracloud quota request`.",
	Example: `  ankra credentials ankracloud quotas
  ankra credentials ankracloud quotas <credential-id> -o json`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
			return formatError
		}
		credentialID := ""
		if len(args) == 1 {
			resolved, resolveError := resolveProviderCredentialID("ankracloud", args[0])
			if resolveError != nil {
				return resolveError
			}
			credentialID = resolved
		}
		report, readError := apiClient.GetAnkraCloudAccountQuotas(credentialID)
		if readError != nil {
			return ankraCloudAccountQuotaError("reading the Ankra Cloud account quota", readError)
		}
		if handled, renderError := renderStructured(cmd, report); renderError != nil || handled {
			return renderError
		}
		printClusterQuotaReport(cmd.OutOrStdout(), report)
		return nil
	},
}

var clusterQuotasCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:     "quotas <cluster_id|name>",
	Aliases: []string{"quota"},
	Short:   "Show the provider account quota a cluster Ankra built draws on",
	Long: "Show each limit of the provider account a cluster Ankra built draws on, read through the cluster's own " +
		"credential: what the account already holds and what is left, so a node group or a scale that would not fit is " +
		"seen before it fails. A limit the provider does not report is shown as unknown, which is not a limit of zero.\n\n" +
		"Reported for clusters on " + quotaClusterKindsSentence + ". AWS has no quota report yet (exit 2, naming where " +
		"to read the limits), and an imported cluster has no provider account Ankra reads (exit 2). For an Ankra Cloud " +
		"Kubernetes cluster, see `ankra cluster managed quota`.",
	Example: `  ankra cluster quotas my-cluster
  ankra cluster quotas my-cluster -o json`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if _, formatError := structuredFormatFromFlags(cmd); formatError != nil {
			return formatError
		}
		clusterID, resolveError := resolveClusterArg(args[0])
		if resolveError != nil {
			return resolveError
		}
		cluster, lookupError := apiClient.GetClusterByID(clusterID)
		if lookupError != nil {
			return fmt.Errorf("looking up cluster %q: %w", args[0], lookupError)
		}
		switch {
		case cluster.Kind == "aws":
			return errAWSQuotaUnsupported
		case cluster.Kind == string(client.ManagedK8sProviderAnkraCloudK8s):
			return withExitCode(exitUsage, fmt.Errorf(
				"%s is an Ankra Cloud Kubernetes cluster: read the Ankra Cloud account quota it draws on with "+
					"`ankra cluster managed quota` (`--credential-id` when the cluster uses a stored credential)", args[0]))
		case cluster.Kind == "":
			return fmt.Errorf("the platform did not report what kind of cluster %s is, so its quota cannot be read", args[0])
		case !quotaClusterKinds[cluster.Kind]:
			return withExitCode(exitUsage, fmt.Errorf(
				"%s has no provider quota Ankra reads (its kind is %s); quotas are reported for clusters Ankra builds on %s",
				args[0], cluster.Kind, quotaClusterKindsSentence))
		}
		report, readError := apiClient.GetClusterQuotas(cluster.Kind, clusterID)
		if readError != nil {
			return providerQuotaError(fmt.Sprintf("reading the quota of cluster %s", args[0]), readError)
		}
		if handled, renderError := renderStructured(cmd, report); renderError != nil || handled {
			return renderError
		}
		printClusterQuotaReport(cmd.OutOrStdout(), report)
		return nil
	},
})

// credentialQuotaParents maps each provider with a credential quota report
// to its `ankra credentials <provider>` command.
func credentialQuotaParents() map[string]*cobra.Command {
	return map[string]*cobra.Command{
		"hetzner":      hetznerCredCmd,
		"ovh":          ovhCredCmd,
		"upcloud":      upcloudCredCmd,
		"digitalocean": digitaloceanCredCmd,
		"scaleway":     scalewayCredCmd,
		"proxmox":      proxmoxCredCmd,
		"morpheus":     morpheusCredCmd,
		"azure":        azureCredCmd,
	}
}

func init() {
	parents := credentialQuotaParents()
	for _, provider := range client.QuotaProviders {
		parent, known := parents[provider]
		if !known {
			panic(fmt.Sprintf("no `ankra credentials %s` command for the quota report", provider))
		}
		quotasCmd := newCredentialQuotasCmd(provider)
		capacityCmd := newCredentialCapacityCmd(provider)
		registerStructuredOutputFlags(quotasCmd, capacityCmd)
		if provider == "ovh" {
			// OVHcloud sells limits in tiers the platform can switch a
			// region to (ovh_quota_request.go).
			quotasCmd.AddCommand(ovhQuotaSubcommands()...)
		}
		parent.AddCommand(quotasCmd, capacityCmd)
	}
	awsCredCmd.AddCommand(awsCredentialQuotasCmd)
	registerStructuredOutputFlags(ankraCloudCredentialQuotasCmd)
	ankraCloudCredentialCmd.AddCommand(ankraCloudCredentialQuotasCmd)
	registerStructuredOutputFlags(clusterQuotasCmd)
	clusterCmd.AddCommand(clusterQuotasCmd)
}
