package cmd

import (
	"fmt"
	"io"
	"strconv"
	"text/tabwriter"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

// Print each platform value as one cell, including user-supplied names,
// actors and history details. Escape terminal controls in human output.
func boxRow(w io.Writer, values ...any) {
	for i, value := range values {
		if i > 0 {
			_, _ = fmt.Fprint(w, "\t")
		}
		_, _ = fmt.Fprint(w, pagesTerminalText(fmt.Sprint(value)))
	}
	_, _ = fmt.Fprintln(w)
}

func printBoxResult(cmd *cobra.Command, result any) error {
	w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
	var cursor string
	switch value := result.(type) {
	case *client.BoxList:
		printBoxes(w, value.Boxes)
		cursor = value.NextCursor
	case *client.BoxResponse:
		b := value.Box
		printBoxes(w, []client.Box{b})
		boxRow(w, "ID", b.ID)
		boxRow(w, "Created", b.CreatedAt, "by", b.CreatedBy)
		if b.LastUsedAt != "" {
			boxRow(w, "Last used", b.LastUsedAt)
		}
		idle := "never"
		if b.Settings.IdleMinutes != 0 {
			idle = strconv.Itoa(b.Settings.IdleMinutes) + "m"
		}
		boxRow(w, "Pause after", idle)
		boxRow(w, "Wake on connect", b.Settings.WakeOnConnect)
		boxRow(w, "Keeps memory", b.KeepsMemory)
		boxRow(w, "Outbound access", b.Settings.Reach, b.Settings.NetworkID)
		if b.Recovery != "" {
			boxRow(w, "Recovery", b.Recovery)
		}
	case *client.BoxFork:
		printBoxes(w, value.Boxes)
	case *client.BoxPortList:
		printBoxPorts(w, value.Ports)
	case *client.BoxPort:
		printBoxPorts(w, []client.BoxPort{*value})
	case unpublishedBoxPort:
		_, _ = fmt.Fprintf(w, "Removed the address for port %d of %s.\n", value.Port, value.Box)
	case *client.BoxSnapshotList:
		printBoxSnapshots(w, value.Snapshots)
	case *client.BoxSnapshot:
		printBoxSnapshots(w, []client.BoxSnapshot{*value})
	case *client.BoxHistory:
		boxRow(w, "WHEN", "WHO", "VIA", "ACTION", "DETAIL")
		for _, event := range value.Events {
			boxRow(w, event.OccurredAt, event.Actor, event.Via, event.Action, event.Detail)
		}
		cursor = value.NextCursor
	case *client.BoxUsage:
		boxRow(w, "MONTH", "AWAKE (s)", "COST (EUR)", "HOURLY RATE (EUR)", "MONTHLY CAP (EUR)")
		boxRow(w, value.Month, value.AwakeSeconds, boxEuros(value.CostMillicents), boxEuros(int64(value.HourlyMillicents)), boxEuros(int64(value.MonthlyCapCents)*1000))
	default:
		return fmt.Errorf("unknown box response %T", result)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if cursor != "" {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Next page: --cursor %q\n", cursor)
	}
	return nil
}

func boxEuros(millicents int64) string {
	return fmt.Sprintf("%d.%05d", millicents/100000, millicents%100000)
}

func printBoxes(w io.Writer, boxes []client.Box) {
	if len(boxes) == 0 {
		_, _ = fmt.Fprintln(w, "No boxes found.")
		return
	}
	boxRow(w, "NAME", "STATE", "SIZE", "LOCATION", "ZONE", "SOURCE", "SNAPSHOTS", "FAILURE")
	for _, box := range boxes {
		source := box.Template
		if box.SourceSnapshotName != "" {
			source = "snapshot " + box.SourceSnapshotName
		}
		count := "-"
		if box.SnapshotCount != nil {
			count = strconv.Itoa(*box.SnapshotCount)
		}
		boxRow(w, box.Name, box.State, box.Size, box.Location, box.Zone, source, count, box.FailureReason)
	}
}

func printBoxPorts(w io.Writer, ports []client.BoxPort) {
	if len(ports) == 0 {
		_, _ = fmt.Fprintln(w, "No ports published.")
		return
	}
	boxRow(w, "PORT", "ACCESS", "ADDRESS")
	for _, port := range ports {
		boxRow(w, port.Port, port.Access, port.URL)
	}
}

func printBoxSnapshots(w io.Writer, snapshots []client.BoxSnapshot) {
	if len(snapshots) == 0 {
		_, _ = fmt.Fprintln(w, "No snapshots found.")
		return
	}
	boxRow(w, "NAME", "STATE", "CREATED", "SIZE (bytes)", "ID")
	for _, snapshot := range snapshots {
		size := "-"
		if snapshot.SizeBytes > 0 {
			size = strconv.FormatInt(snapshot.SizeBytes, 10)
		}
		boxRow(w, snapshot.Name, snapshot.State, snapshot.CreatedAt, size, snapshot.ID)
	}
}
