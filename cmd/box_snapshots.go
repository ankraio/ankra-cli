package cmd

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"ankra/internal/client"

	"github.com/google/uuid"
	"github.com/spf13/cobra"
)

func addBoxSnapshots() {
	snapshots := &cobra.Command{Use: "snapshot", Short: "Manage saved copies of a box's files", Example: "  ankra box snapshot list checkout"}
	boxCmd.AddCommand(snapshots)
	boxLeaf(snapshots, "list <box>", "List a box's snapshots", "snapshot list checkout", onBox(func(ctx context.Context, id uuid.UUID) (any, error) {
		return apiClient.ListBoxSnapshots(ctx, id)
	}))
	save := boxLeaf(snapshots, "save <box>", "Save the files in a box", "snapshot save checkout --name clean", runBoxSnapshotSave)
	remove := boxLeaf(snapshots, "delete <box>", "Permanently delete a snapshot", "snapshot delete checkout --name clean", runBoxSnapshotDelete)
	for _, cmd := range []*cobra.Command{save, remove} {
		cmd.Flags().String("name", "", "Snapshot name")
		_ = cmd.MarkFlagRequired("name")
	}
	restore := boxLeaf(boxCmd, "restore <box>", "Replace current files from a snapshot and restart", "restore checkout --snapshot clean", runBoxRestore)
	restore.Flags().String("snapshot", "", "Name of a snapshot of this box")
	_ = restore.MarkFlagRequired("snapshot")
	for _, cmd := range []*cobra.Command{remove, restore} {
		cmd.Flags().Bool("yes", false, "Skip the confirmation prompt")
	}
}

func runBoxSnapshotSave(ctx context.Context, cmd *cobra.Command, args []string) (any, error) {
	name := mustFlagString(cmd, "name")
	if err := validateBoxName(name); err != nil {
		return nil, err
	}
	b, err := resolveBox(ctx, args[0])
	if err != nil {
		return nil, err
	}
	return apiClient.SaveBoxSnapshot(ctx, b.ID, name)
}

func runBoxSnapshotDelete(ctx context.Context, cmd *cobra.Command, args []string) (any, error) {
	b, snapshot, err := resolveBoxSnapshot(ctx, args[0], mustFlagString(cmd, "name"))
	if err != nil {
		return nil, err
	}
	confirmation := boxConfirmation{
		box: b, checkCommand: "snapshot list",
		question: fmt.Sprintf("Permanently delete snapshot %q of box %q?", snapshot.Name, b.Name),
	}
	return confirmation.apply(cmd, func(ctx context.Context) (any, error) {
		return apiClient.DeleteBoxSnapshot(ctx, b.ID, snapshot.ID)
	})
}

func runBoxRestore(ctx context.Context, cmd *cobra.Command, args []string) (any, error) {
	b, snapshot, err := resolveBoxSnapshot(ctx, args[0], mustFlagString(cmd, "snapshot"))
	if err != nil {
		return nil, err
	}
	if snapshot.State != "available" {
		return nil, withExitCode(exitBlocked, fmt.Errorf("snapshot %q is %s and cannot be restored", snapshot.Name, snapshot.State))
	}
	confirmation := boxConfirmation{
		box: b, checkCommand: "get",
		question: fmt.Sprintf("Replace the files in %q with snapshot %q and restart? Unsaved changes and running programs will be lost.", b.Name, snapshot.Name),
	}
	return confirmation.apply(cmd, func(ctx context.Context) (any, error) {
		return apiClient.RestoreBoxSnapshot(ctx, b.ID, snapshot.ID)
	})
}

func matchingSnapshot(ctx context.Context, b client.Box, name string) (client.BoxSnapshot, error) {
	var found client.BoxSnapshot
	if b.ID == uuid.Nil {
		return found, errors.New("invalid source box ID")
	}
	snapshots, err := apiClient.ListBoxSnapshots(ctx, b.ID)
	if err != nil {
		return found, err
	}
	for _, snapshot := range snapshots.Snapshots {
		if snapshot.Name != name {
			continue
		}
		if snapshot.ID == uuid.Nil {
			return found, errors.New("invalid snapshot ID")
		}
		if found.ID != uuid.Nil {
			return found, boxUsageError(fmt.Sprintf("multiple snapshots on %q are named %q", b.Name, name))
		}
		found = snapshot
	}
	return found, nil
}

func resolveBoxSnapshot(ctx context.Context, source, name string) (client.Box, client.BoxSnapshot, error) {
	if err := validateBoxName(name); err != nil {
		return client.Box{}, client.BoxSnapshot{}, err
	}
	b, err := resolveBox(ctx, source)
	if err != nil {
		return b, client.BoxSnapshot{}, err
	}
	snapshot, err := matchingSnapshot(ctx, b, name)
	if err == nil && snapshot.ID == uuid.Nil {
		err = withExitCode(exitNotFound, fmt.Errorf("snapshot %q was not found on box %q", name, source))
	}
	return b, snapshot, err
}

// Bare snapshot names are convenient for small projects. A name is local
// to one box, so finish the search across every page before copying files.
func boxCreateSource(ctx context.Context, selector string) (client.BoxSnapshot, error) {
	var found client.BoxSnapshot
	var err error
	if source, name, qualified := strings.Cut(selector, "/"); qualified {
		_, found, err = resolveBoxSnapshot(ctx, source, name)
	} else {
		found, err = projectSnapshot(ctx, selector)
	}
	if err == nil && found.State != "available" {
		err = withExitCode(exitBlocked, fmt.Errorf("snapshot %q is %s and cannot be copied", found.Name, found.State))
	}
	return found, err
}

func projectSnapshot(ctx context.Context, name string) (client.BoxSnapshot, error) {
	var found client.BoxSnapshot
	if err := validateBoxName(name); err != nil {
		return found, err
	}
	query := client.BoxQuery{Limit: 100}
	seen := map[string]bool{}
	for {
		page, err := apiClient.ListBoxes(ctx, query)
		if err != nil {
			return found, err
		}
		for _, b := range page.Boxes {
			if b.SnapshotCount != nil && *b.SnapshotCount == 0 {
				continue
			}
			match, err := matchingSnapshot(ctx, b, name)
			if err != nil {
				return found, err
			}
			if match.ID == uuid.Nil {
				continue
			}
			if found.ID != uuid.Nil {
				return found, boxUsageError("more than one box has that snapshot, specify --snapshot BOX/NAME")
			}
			found = match
		}
		if page.NextCursor == "" {
			break
		}
		if seen[page.NextCursor] {
			return found, errors.New("the platform repeated a page, specify --snapshot BOX/NAME")
		}
		seen[page.NextCursor] = true
		query.Cursor = page.NextCursor
	}
	if found.ID == uuid.Nil {
		return found, withExitCode(exitNotFound, fmt.Errorf("snapshot %q was not found in this project", name))
	}
	return found, nil
}
