package cmd

// `ankra dns`: one place for every zone the organisation reaches, whichever
// provider hosts it. The zone list comes from the platform's DNS overview,
// and each record operation is routed to the API family that owns the zone:
// Cloudflare, the organisation's Ankra zone, a cluster's generated zone, or
// Avura. Zones in the customer's own DNS account (custom zones) are written
// by external-dns and checked with `ankra dns verify`.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

var dnsCmd = &cobra.Command{
	Use:   "dns",
	Short: "Manage every DNS zone and record the organisation reaches",
	Long: `Manage DNS for the organisation in one place, whichever provider hosts the zone.

Ankra is both a DNS host and a DNS client:

  ankra        Zones Ankra hosts: the organisation zone and each cluster's
  ankra_cloud  generated <cluster>.<org> zone, on Ankra or on Ankra Cloud.
  cloudflare   Zones in your Cloudflare account, through a connected credential.
  avura        Domains your linked Avura tenant shared with Ankra.
  custom       Zones in any other DNS account; external-dns on your clusters
               publishes into them and Ankra does not list their records.

Records in a cluster zone are published by external-dns from Ingress and
Service annotations, so they are read-only here: change the Ingress or Service.

  ankra dns zones
  ankra dns records example.com
  ankra dns add example.com app A 203.0.113.10 --ttl 300
  ankra dns update example.com <record-id> 203.0.113.11
  ankra dns delete example.com <record-id>
  ankra dns verify

This group supersedes 'ankra org dns', 'ankra org cloudflare' (records and
domains) and 'ankra org custom-dns-zones' for day-to-day record work; those
commands keep working. Connecting credentials stays under
'ankra org cloudflare connect' and 'ankra org custom-dns-zones'.`,
}

// dnsZoneFamily is the API family that owns a zone's records.
type dnsZoneFamily int

const (
	dnsFamilyUnknown dnsZoneFamily = iota
	dnsFamilyCloudflare
	dnsFamilyOrganisationZone
	dnsFamilyClusterZone
	dnsFamilyAvura
	dnsFamilyCustom
)

// dnsFamilyFor routes a zone to the family that owns its records.
func dnsFamilyFor(zone client.DNSDomain) dnsZoneFamily {
	switch {
	case zone.Provider == client.DNSProviderCustom:
		return dnsFamilyCustom
	case zone.Provider == client.DNSProviderCloudflare:
		return dnsFamilyCloudflare
	case zone.Scope == client.DNSScopeCluster:
		return dnsFamilyClusterZone
	case zone.Provider == client.DNSProviderAvura:
		return dnsFamilyAvura
	case zone.Provider == client.DNSProviderAnkra || zone.Provider == client.DNSProviderAnkraCloud:
		return dnsFamilyOrganisationZone
	default:
		return dnsFamilyUnknown
	}
}

// dnsRecordRow is one record in the shape every family renders to. TTL nil
// means the provider's automatic TTL; Proxied nil means the provider has no
// proxy. Owner says who wrote the record and OwnerID is the external-dns
// owner id when the record carries one.
type dnsRecordRow struct {
	ID         string `json:"id,omitempty" yaml:"id,omitempty"`
	Name       string `json:"name" yaml:"name"`
	RecordType string `json:"record_type" yaml:"record_type"`
	Content    string `json:"content" yaml:"content"`
	TTL        *int   `json:"ttl,omitempty" yaml:"ttl,omitempty"`
	Proxied    *bool  `json:"proxied,omitempty" yaml:"proxied,omitempty"`
	Priority   *int   `json:"priority,omitempty" yaml:"priority,omitempty"`
	Comment    string `json:"comment,omitempty" yaml:"comment,omitempty"`
	State      string `json:"state,omitempty" yaml:"state,omitempty"`
	Owner      string `json:"owner" yaml:"owner"`
	OwnerID    string `json:"owner_id,omitempty" yaml:"owner_id,omitempty"`
}

// dnsOwnerExternalDNS is the owner value of a record external-dns publishes.
const dnsOwnerExternalDNS = "external-dns"

// ownerLabel renders the OWNER column: the owner, plus the external-dns owner
// id when there is one.
func (row dnsRecordRow) ownerLabel() string {
	owner := row.Owner
	if owner == "" {
		owner = "unknown"
	}
	if row.OwnerID != "" {
		return fmt.Sprintf("%s (%s)", owner, row.OwnerID)
	}
	return owner
}

// zoneClusterLabel names the zone's cluster for messages, falling back to its
// id.
func zoneClusterLabel(zone client.DNSDomain) string {
	if name := stringValue(zone.ClusterName); name != "" {
		return name
	}
	return stringValue(zone.ClusterID)
}

// dnsOverviewError turns a failed overview read into the message the user
// acts on.
func dnsOverviewError(err error, action string) error {
	if errors.Is(err, client.ErrDNSOverviewNotServed) {
		return errors.New("this Ankra API does not serve the DNS overview yet; update the platform. " +
			"Until then use 'ankra org dns', 'ankra org cloudflare' and 'ankra org custom-dns-zones'")
	}
	if errors.Is(err, client.ErrDNSNotFound) {
		return withExitCode(exitNotFound, fmt.Errorf("%s: %w", action, err))
	}
	return fmt.Errorf("%s: %w", action, err)
}

// printDNSDomainErrors writes each provider the overview could not read to
// stderr as a warning.
func printDNSDomainErrors(errorWriter io.Writer, providerErrors []client.DNSDomainError) {
	for _, providerError := range providerErrors {
		_, _ = fmt.Fprintf(errorWriter, "Warning: could not read %s zones: %s\n",
			providerError.Provider, providerError.Detail)
	}
}

// normaliseDNSName lowercases a DNS name and drops a trailing dot.
func normaliseDNSName(name string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(name), "."))
}

// resolveDNSZone resolves a zone reference - its apex name or its provider
// zone id - against the overview. provider narrows the match when the same
// name is reachable through several providers.
func resolveDNSZone(ctx context.Context, errorWriter io.Writer, reference, provider string) (*client.DNSDomain, error) {
	normalisedReference := normaliseDNSName(reference)
	if normalisedReference == "" {
		return nil, withExitCode(exitUsage, errors.New("a zone name or zone id is required"))
	}
	overview, err := apiClient.ListDNSDomains(ctx)
	if err != nil {
		return nil, dnsOverviewError(err, "list DNS zones")
	}
	var matches []client.DNSDomain
	for _, zone := range overview.Items {
		isMatch := normaliseDNSName(zone.Name) == normalisedReference ||
			(zone.ZoneID != nil && *zone.ZoneID == strings.TrimSpace(reference))
		if !isMatch {
			continue
		}
		if provider != "" && !strings.EqualFold(zone.Provider, provider) {
			continue
		}
		matches = append(matches, zone)
	}
	switch len(matches) {
	case 0:
		printDNSDomainErrors(errorWriter, overview.Errors)
		return nil, withExitCode(exitNotFound,
			fmt.Errorf("no zone named %q is reachable; run 'ankra dns zones'", reference))
	case 1:
		return &matches[0], nil
	default:
		candidates := make([]string, 0, len(matches))
		for _, zone := range matches {
			candidate := fmt.Sprintf("%s (provider %s, scope %s", zone.Name, zone.Provider, zone.Scope)
			if cluster := zoneClusterLabel(zone); cluster != "" {
				candidate += ", cluster " + cluster
			}
			candidates = append(candidates, candidate+")")
		}
		return nil, withExitCode(exitUsage, fmt.Errorf("%q matches several zones, disambiguate with --provider:\n  %s",
			reference, strings.Join(candidates, "\n  ")))
	}
}

// refuseUnwritableZone refuses a record write the zone's family cannot take,
// naming where the record is changed instead.
func refuseUnwritableZone(zone client.DNSDomain) error {
	switch dnsFamilyFor(zone) {
	case dnsFamilyClusterZone:
		return withExitCode(exitUsage, fmt.Errorf(
			"%s is the generated zone of cluster %s: external-dns publishes its records from Ingress and Service "+
				"annotations (external-dns.alpha.kubernetes.io/hostname). Change the Ingress or Service instead",
			zone.Name, zoneClusterLabel(zone)))
	case dnsFamilyCustom:
		return customZoneRefusal(zone)
	case dnsFamilyUnknown:
		return withExitCode(exitUsage, fmt.Errorf(
			"%s is hosted by provider %q, which this CLI cannot write to; update the CLI", zone.Name, zone.Provider))
	}
	if zone.RecordAccess != client.DNSRecordAccessReadWrite {
		return withExitCode(exitUsage, fmt.Errorf(
			"the records of %s are %s to Ankra, so it cannot change them", zone.Name, recordAccessLabel(zone.RecordAccess)))
	}
	return nil
}

// recordAccessLabel words a record access level for a refusal message.
func recordAccessLabel(access string) string {
	switch access {
	case client.DNSRecordAccessRead:
		return "read-only"
	case client.DNSRecordAccessNone:
		return "not readable"
	default:
		return access
	}
}

// customZoneRefusal explains that a custom zone's records live in the
// customer's own DNS account.
func customZoneRefusal(zone client.DNSDomain) error {
	credential := stringValue(zone.CredentialName)
	where := "your own DNS account"
	if credential != "" {
		where = fmt.Sprintf("your own DNS account (credential %q)", credential)
	}
	return withExitCode(exitUsage, fmt.Errorf(
		"the records of %s live in %s: external-dns publishes hostnames there and Ankra does not list or edit them. "+
			"Manage them at your DNS provider, and check the zone with 'ankra dns verify %s'",
		zone.Name, where, zone.Name))
}

// refuseExternalDNSRecord refuses changing a record external-dns owns: it
// would be rewritten on the next sync.
func refuseExternalDNSRecord(zone client.DNSDomain, row dnsRecordRow) error {
	if row.Owner != dnsOwnerExternalDNS {
		return nil
	}
	publisher := "external-dns on a cluster"
	if cluster := zoneClusterLabel(zone); cluster != "" {
		publisher = "external-dns on cluster " + cluster
	} else if row.OwnerID != "" {
		publisher = fmt.Sprintf("external-dns (owner %s)", row.OwnerID)
	}
	return withExitCode(exitUsage, fmt.Errorf(
		"%s %s is published by %s; change the Ingress/Service instead", row.RecordType, row.Name, publisher))
}

// printSupersededHint points a user of an older DNS command at `ankra dns`.
// It writes to stderr so the command's stdout stays parseable.
func printSupersededHint(errorWriter io.Writer) {
	_, _ = fmt.Fprintln(errorWriter,
		"Hint: 'ankra dns' manages every zone the organisation reaches (Ankra, Cloudflare, Avura, cluster and custom zones) in one place.")
}

func init() {
	for _, superseded := range []*cobra.Command{orgCloudflareCmd, orgDnsCmd} {
		superseded.PersistentPreRunE = func(cmd *cobra.Command, args []string) error {
			printSupersededHint(cmd.ErrOrStderr())
			return persistentPreRunE(cmd, args)
		}
	}
	rootCmd.AddCommand(dnsCmd)
}
