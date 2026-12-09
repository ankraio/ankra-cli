package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/spf13/cobra"
)

// maximumClusterZoneRecordPages bounds the cursor walk of a cluster zone, so a
// platform that keeps answering a cursor cannot hold the command forever.
const maximumClusterZoneRecordPages = 200

var dnsRecordsCmd = &cobra.Command{
	Use:   "records <zone>",
	Short: "List the records in a DNS zone, with who owns each one",
	Long: `List a zone's records. The zone is its apex name or its provider zone id,
as 'ankra dns zones' shows it.

OWNER says who wrote each record: "ankra" or "external" in a Cloudflare zone,
and in a zone Ankra hosts the writer itself - "external-dns (<owner id>)" for
a record a cluster's external-dns publishes, "platform", "user" or "system".
A record external-dns owns is changed through the Ingress or Service that
publishes it, not here.

The records of a custom zone live in your own DNS account and are not listed;
check them with 'ankra dns verify <zone>'.

  ankra dns records example.com
  ankra dns records example.com --type A --name app
  ankra dns records production.acme.ankra.cc -o json`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		format, err := structuredFormatFromFlags(cmd)
		if err != nil {
			return err
		}
		provider, _ := cmd.Flags().GetString("provider")
		typeFilter, _ := cmd.Flags().GetString("type")
		nameFilter, _ := cmd.Flags().GetString("name")

		ctx, cancel := context.WithTimeout(cmd.Context(), 120*time.Second)
		defer cancel()

		zone, err := resolveDNSZone(ctx, cmd.ErrOrStderr(), args[0], provider)
		if err != nil {
			return err
		}
		rows, err := listDNSZoneRecords(ctx, cmd.ErrOrStderr(), *zone, nameFilter, typeFilter)
		if err != nil {
			return err
		}
		document := dnsRecordsDocument{
			Zone:        zone.Name,
			Provider:    zone.Provider,
			Scope:       zone.Scope,
			ClusterName: zoneClusterLabel(*zone),
			Items:       rows,
		}
		if document.Items == nil {
			document.Items = []dnsRecordRow{}
		}
		if format != outputDefault {
			_, err := renderStructured(cmd, document)
			return err
		}
		renderDNSRecordRows(cmd.OutOrStdout(), *zone, rows)
		return nil
	},
}

// dnsRecordsDocument is what `ankra dns records -o json|yaml` prints.
type dnsRecordsDocument struct {
	Zone        string         `json:"zone" yaml:"zone"`
	Provider    string         `json:"provider" yaml:"provider"`
	Scope       string         `json:"scope" yaml:"scope"`
	ClusterName string         `json:"cluster_name,omitempty" yaml:"cluster_name,omitempty"`
	Items       []dnsRecordRow `json:"items" yaml:"items"`
}

// listDNSZoneRecords reads a zone's records through the family that owns it
// and returns them in the shared row shape, filtered by name and type.
func listDNSZoneRecords(ctx context.Context, errorWriter io.Writer, zone client.DNSDomain,
	nameFilter, typeFilter string) ([]dnsRecordRow, error) {
	wantedType := strings.ToUpper(strings.TrimSpace(typeFilter))
	family := dnsFamilyFor(zone)
	if family == dnsFamilyCustom {
		return nil, customZoneRefusal(zone)
	}
	if zone.RecordAccess == client.DNSRecordAccessNone {
		return nil, withExitCode(exitUsage, fmt.Errorf("the records of %s are not readable to Ankra", zone.Name))
	}

	var rows []dnsRecordRow
	switch family {
	case dnsFamilyCloudflare:
		credential := stringValue(zone.CredentialName)
		domainID, err := cloudflareDomainIDForZone(ctx, zone)
		if err != nil {
			return nil, err
		}
		serverNameFilter := ""
		if nameFilter != "" {
			serverNameFilter = qualifyDNSName(nameFilter, zone.Name)
		}
		list, err := apiClient.ListCloudflareRecords(ctx, credential, domainID, serverNameFilter, wantedType)
		if err != nil {
			return nil, cloudflareError(err, "list DNS records")
		}
		if list.IsTruncated {
			_, _ = fmt.Fprintln(errorWriter, "Note: more records exist than were listed. Narrow with --name or --type.")
		}
		for _, record := range list.Items {
			rows = append(rows, cloudflareRecordRow(record))
		}
	case dnsFamilyOrganisationZone:
		list, err := apiClient.ListOrganisationDnsRecords(ctx)
		if err != nil {
			return nil, fmt.Errorf("list DNS records: %w", err)
		}
		for _, record := range list.Items {
			rows = append(rows, organisationRecordRow(record))
		}
	case dnsFamilyClusterZone:
		clusterRows, err := listClusterZoneRecordRows(ctx, zone)
		if err != nil {
			return nil, err
		}
		rows = clusterRows
	case dnsFamilyAvura:
		domainID, err := avuraDomainIDForZone(ctx, zone)
		if err != nil {
			return nil, err
		}
		list, err := apiClient.ListAvuraRecords(ctx, domainID)
		if err != nil {
			return nil, dnsOverviewError(err, "list Avura records")
		}
		for _, record := range list.Items {
			rows = append(rows, avuraRecordRow(record))
		}
	default:
		return nil, withExitCode(exitUsage, fmt.Errorf(
			"%s is hosted by provider %q, which this CLI cannot read; update the CLI", zone.Name, zone.Provider))
	}
	return filterDNSRecordRows(rows, zone.Name, nameFilter, wantedType), nil
}

// listClusterZoneRecordRows walks every page of a cluster zone's records.
func listClusterZoneRecordRows(ctx context.Context, zone client.DNSDomain) ([]dnsRecordRow, error) {
	clusterID := stringValue(zone.ClusterID)
	if clusterID == "" {
		return nil, fmt.Errorf("the platform reported cluster zone %s without its cluster id", zone.Name)
	}
	var rows []dnsRecordRow
	cursor := ""
	seenCursors := map[string]bool{}
	for page := 0; page < maximumClusterZoneRecordPages; page++ {
		result, err := apiClient.ListClusterDNSZoneRecords(ctx, clusterID, cursor)
		if err != nil {
			return nil, dnsOverviewError(err, "list cluster zone records")
		}
		for _, record := range result.Items {
			rows = append(rows, dnsRecordRow{
				ID:         stringValue(record.ID),
				Name:       record.Name,
				RecordType: record.RecordType,
				Content:    record.Content,
				TTL:        positiveTTL(record.TTL),
				Owner:      record.Source,
				OwnerID:    stringValue(record.Owner),
			})
		}
		next := stringValue(result.NextCursor)
		if next == "" || seenCursors[next] {
			return rows, nil
		}
		seenCursors[next] = true
		cursor = next
	}
	return nil, fmt.Errorf("cluster zone %s has more than %d pages of records; the listing stopped there",
		zone.Name, maximumClusterZoneRecordPages)
}

func positiveTTL(ttl int) *int {
	if ttl <= 0 {
		return nil
	}
	return &ttl
}

func cloudflareRecordRow(record client.CloudflareRecord) dnsRecordRow {
	row := dnsRecordRow{
		ID:         record.ID,
		Name:       record.Name,
		RecordType: record.RecordType,
		Content:    record.Content,
		Priority:   record.Priority,
		Comment:    record.Comment,
		Owner:      record.ManagedBy,
	}
	if !record.IsTTLAutomatic {
		row.TTL = positiveTTL(record.TTL)
	}
	proxied := record.Proxied
	row.Proxied = &proxied
	return row
}

func organisationRecordRow(record client.DnsRecord) dnsRecordRow {
	owner := record.Source
	if owner == "" {
		owner = "ankra"
	}
	return dnsRecordRow{
		ID:         record.ID,
		Name:       record.Name,
		RecordType: record.RecordType,
		Content:    record.Content,
		TTL:        record.TTL,
		Proxied:    record.Proxied,
		Comment:    stringValue(record.Comment),
		State:      record.State,
		Owner:      owner,
	}
}

func avuraRecordRow(record client.AvuraRecord) dnsRecordRow {
	return dnsRecordRow{
		ID:         record.ID,
		Name:       record.Name,
		RecordType: record.RecordType,
		Content:    record.Content,
		TTL:        record.TTL,
		Owner:      "avura",
	}
}

// qualifyDNSName turns a label, '@' or a full name into the full name inside
// the zone.
func qualifyDNSName(name, zoneName string) string {
	normalisedName := normaliseDNSName(name)
	normalisedZone := normaliseDNSName(zoneName)
	switch {
	case normalisedName == "@" || normalisedName == normalisedZone:
		return normalisedZone
	case strings.HasSuffix(normalisedName, "."+normalisedZone):
		return normalisedName
	default:
		return normalisedName + "." + normalisedZone
	}
}

// dnsLabelInZone turns a record name into its label relative to the zone,
// the form the organisation zone and Avura record routes take. It accepts a
// bare label, '@' for the apex, or a fully-qualified name inside the zone
// (with or without a trailing dot). A name ending in a dot that is not inside
// the zone, or a dotted name ending in the zone's top-level label without
// being inside the zone (www.other.example for zone acme.example), is a name
// outside the zone and is refused with exit 2.
func dnsLabelInZone(name, zoneName string) (string, error) {
	trimmedName := strings.ToLower(strings.TrimSpace(name))
	isAbsolute := strings.HasSuffix(trimmedName, ".")
	normalisedName := strings.TrimSuffix(trimmedName, ".")
	normalisedZone := normaliseDNSName(zoneName)
	switch {
	case normalisedName == "":
		return "", withExitCode(exitUsage, errors.New("a record name is required; use '@' for the zone itself"))
	case normalisedName == "@" || normalisedName == normalisedZone:
		return "@", nil
	case strings.HasSuffix(normalisedName, "."+normalisedZone):
		return strings.TrimSuffix(normalisedName, "."+normalisedZone), nil
	}
	zoneLabels := strings.Split(normalisedZone, ".")
	looksFullyQualified := isAbsolute ||
		(strings.Contains(normalisedName, ".") &&
			strings.HasSuffix(normalisedName, "."+zoneLabels[len(zoneLabels)-1]))
	if looksFullyQualified {
		return "", withExitCode(exitUsage, fmt.Errorf(
			"%s is outside the zone %s; give a label, '@', or a name ending in .%s",
			strings.TrimSpace(name), normalisedZone, normalisedZone))
	}
	return normalisedName, nil
}

func filterDNSRecordRows(rows []dnsRecordRow, zoneName, nameFilter, wantedType string) []dnsRecordRow {
	wantedName := ""
	if strings.TrimSpace(nameFilter) != "" {
		wantedName = qualifyDNSName(nameFilter, zoneName)
	}
	var kept []dnsRecordRow
	for _, row := range rows {
		if wantedType != "" && !strings.EqualFold(row.RecordType, wantedType) {
			continue
		}
		if wantedName != "" && qualifyDNSName(row.Name, zoneName) != wantedName {
			continue
		}
		kept = append(kept, row)
	}
	return kept
}

// cloudflareDomainIDForZone returns the Cloudflare zone id of an overview
// zone, resolving it by name when the overview did not carry one.
func cloudflareDomainIDForZone(ctx context.Context, zone client.DNSDomain) (string, error) {
	if zoneID := stringValue(zone.ZoneID); zoneID != "" {
		return zoneID, nil
	}
	return resolveCloudflareDomainID(ctx, stringValue(zone.CredentialName), zone.Name)
}

// avuraDomainIDForZone resolves an overview zone to the Avura domain id the
// record routes take, matching the shared domains by zone id or name.
func avuraDomainIDForZone(ctx context.Context, zone client.DNSDomain) (string, error) {
	domains, err := apiClient.ListAvuraDomains(ctx)
	if err != nil {
		return "", dnsOverviewError(err, "list Avura domains")
	}
	zoneID := stringValue(zone.ZoneID)
	for _, domain := range domains.Items {
		if zoneID != "" && (domain.ZoneID == zoneID || domain.ID == zoneID) {
			return domain.ID, nil
		}
	}
	for _, domain := range domains.Items {
		if normaliseDNSName(domain.Name) == normaliseDNSName(zone.Name) {
			return domain.ID, nil
		}
	}
	return "", withExitCode(exitNotFound, fmt.Errorf(
		"the linked Avura tenant no longer shares %s with Ankra; run 'ankra dns zones'", zone.Name))
}

// resolveDNSRecordRow resolves a record reference - its id, its full name or
// its label - among rows, listing candidates when it is ambiguous.
func resolveDNSRecordRow(rows []dnsRecordRow, zoneName, reference, recordType string) (*dnsRecordRow, error) {
	trimmedReference := strings.TrimSpace(reference)
	for index := range rows {
		if rows[index].ID != "" && rows[index].ID == trimmedReference {
			return &rows[index], nil
		}
	}
	matches := filterDNSRecordRows(rows, zoneName, trimmedReference, strings.ToUpper(recordType))
	switch len(matches) {
	case 0:
		return nil, withExitCode(exitNotFound, fmt.Errorf(
			"no record matches %q in %s; run 'ankra dns records %s'", reference, zoneName, zoneName))
	case 1:
		return &matches[0], nil
	default:
		candidates := make([]string, 0, len(matches))
		for _, row := range matches {
			candidates = append(candidates, fmt.Sprintf("%s %s -> %s (%s)", row.RecordType, row.Name, row.Content, row.ID))
		}
		return nil, withExitCode(exitUsage, fmt.Errorf("%q is ambiguous, disambiguate with --type or use an id:\n  %s",
			reference, strings.Join(candidates, "\n  ")))
	}
}

// errDNSRecordWithoutID is returned for a record the provider lists without
// an id, which no write route can address.
var errDNSRecordWithoutID = errors.New("the platform lists this record without an id, so it cannot be changed here")

func renderDNSRecordRows(out io.Writer, zone client.DNSDomain, rows []dnsRecordRow) {
	if len(rows) == 0 {
		_, _ = fmt.Fprintf(out, "No DNS records in %s.\n", zone.Name)
		return
	}
	showProxy := false
	for _, row := range rows {
		if row.Proxied != nil {
			showProxy = true
			break
		}
	}
	writer := table.NewWriter()
	writer.SetOutputMirror(out)
	writer.SetStyle(table.StyleRounded)
	header := table.Row{"NAME", "TYPE", "CONTENT", "TTL"}
	if showProxy {
		header = append(header, "PROXY")
	}
	header = append(header, "OWNER")
	writer.AppendHeader(header)
	for _, row := range rows {
		ttl := "Auto"
		if row.TTL != nil {
			ttl = fmt.Sprintf("%d", *row.TTL)
		}
		content := row.Content
		if row.Priority != nil {
			content = fmt.Sprintf("%s (priority %d)", content, *row.Priority)
		}
		line := table.Row{row.Name, row.RecordType, truncateForDisplay(content, 46), ttl}
		if showProxy {
			proxy := "-"
			if row.Proxied != nil {
				proxy = "direct"
				if *row.Proxied {
					proxy = "proxied"
				}
			}
			line = append(line, proxy)
		}
		line = append(line, row.ownerLabel())
		writer.AppendRow(line)
	}
	writer.Render()
}

func init() {
	registerStructuredOutputFlags(dnsRecordsCmd)
	dnsRecordsCmd.Flags().String("type", "", "Only records of this type")
	dnsRecordsCmd.Flags().String("name", "", "Only records with this name (label or full name)")
	dnsRecordsCmd.Flags().String("provider", "", "Provider of the zone, when the same name is reachable through several")
	dnsCmd.AddCommand(dnsRecordsCmd)
}
