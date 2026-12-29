package cmd

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"ankra/internal/client"

	"github.com/google/uuid"
	"github.com/spf13/cobra"
)

func addBoxWrites() {
	create := boxLeaf(boxCmd, "create <name>", "Create a box from a template or saved snapshot", "create checkout --on ankra-cloud --size 4c-8g --template node\n  ankra box create copy --snapshot checkout/clean", runBoxCreate)
	create.Flags().String("template", "", "Start from node (default), python, go or empty-debian")
	create.Flags().String("snapshot", "", "Copy files and saved secrets from NAME or BOX/NAME")
	create.MarkFlagsMutuallyExclusive("template", "snapshot")
	create.Flags().String("on", "ankra-cloud", "Where to create the box (currently only ankra-cloud)")
	create.Flags().String("zone", "se-sto1", "Ankra Cloud zone")
	create.Flags().String("size", "4c-8g", "Box size (2c-4g, 4c-8g or 8c-16g)")

	fork := boxLeaf(boxCmd, "fork <box>", "Copy a box, including saved secrets, without its published ports", "fork checkout --name test --count 2", runBoxFork)
	fork.Flags().String("name", "", "Name for a single copy or prefix for numbered copies")
	_ = fork.MarkFlagRequired("name")
	fork.Flags().Int("count", 1, "Number of copies, from 1 to 5")
	for _, command := range []*cobra.Command{create, fork} {
		command.Flags().String("idempotency-key", "", "Retry the same request within 24 hours using the same key. Source box and snapshot names must still identify the originals (default: a fresh key)")
	}

	change := boxLeaf(boxCmd, "update <box>", "Change settings, then restart if the size changes", "update checkout --size 2c-4g --pause-after 30m\n  ankra box update checkout --wake-on-connect=false", runBoxUpdate)
	change.Flags().String("pause-after", "", "Idle duration in whole minutes from 5m to 240m, or never")
	change.Flags().Bool("wake-on-connect", true, "Wake the box on a connection (use =false to disable)")
	change.Flags().String("reach", "", "Outbound access (internet, none or private_network)")
	change.Flags().String("network-id", "", "Network ID for --reach private_network")
	resize := boxLeaf(boxCmd, "resize <box>", "Restart a box at a different size or retry a failed start", "resize checkout --size 2c-4g", runBoxUpdate)
	for _, command := range []*cobra.Command{change, resize} {
		command.Flags().String("size", "", "Restart with 2c-4g, 4c-8g or 8c-16g, discarding any saved memory")
	}
	_ = resize.MarkFlagRequired("size")
}

var boxKeyPattern = regexp.MustCompile("^[!-~]{1,255}$")

func boxKey(cmd *cobra.Command) (string, error) {
	key, _ := cmd.Flags().GetString("idempotency-key")
	if cmd.Flags().Changed("idempotency-key") && !boxKeyPattern.MatchString(key) {
		return "", boxUsageError("--idempotency-key needs 1 to 255 visible ASCII characters")
	}
	return key, nil
}

func boxSize(size string) error {
	switch size {
	case "2c-4g", "4c-8g", "8c-16g":
		return nil
	default:
		return boxUsageError("--size must be 2c-4g, 4c-8g or 8c-16g")
	}
}

func runBoxCreate(ctx context.Context, cmd *cobra.Command, args []string) (any, error) {
	input := client.BoxCreate{Name: args[0], Location: mustFlagString(cmd, "on"), Zone: mustFlagString(cmd, "zone"), Size: mustFlagString(cmd, "size")}
	if err := boxSize(input.Size); err != nil {
		return nil, err
	}
	if input.Location != "ankra-cloud" || input.Zone == "" {
		return nil, boxUsageError("choose --on ankra-cloud and an available zone")
	}
	key, err := boxKey(cmd)
	if err != nil {
		return nil, err
	}
	if cmd.Flags().Changed("snapshot") {
		snapshot, err := boxCreateSource(ctx, mustFlagString(cmd, "snapshot"))
		if err != nil {
			return nil, err
		}
		input.SnapshotID = snapshot.ID
	} else {
		input.Template = "node"
		if cmd.Flags().Changed("template") {
			input.Template = mustFlagString(cmd, "template")
		}
		switch input.Template {
		case "node", "python", "go", "empty-debian":
		default:
			return nil, boxUsageError("--template must be node, python, go or empty-debian")
		}
	}
	// The platform may replay a previously accepted create even if that
	// size is no longer offered. Let it decide for explicit keys.
	if key == "" {
		if err := checkBoxPlacement(ctx, input); err != nil {
			return nil, err
		}
	}
	if input.SnapshotID != uuid.Nil {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "The new box will include any secrets saved in the snapshot.")
	}
	return apiClient.CreateBox(ctx, input, key)
}

func checkBoxPlacement(ctx context.Context, input client.BoxCreate) error {
	options, err := apiClient.ListBoxes(ctx, client.BoxQuery{Limit: 1})
	if err != nil {
		return err
	}
	for _, placement := range options.Placements {
		if placement.Location != input.Location || placement.Zone != input.Zone {
			continue
		}
		for _, rate := range placement.Rates {
			if rate.Size == input.Size {
				return nil
			}
		}
	}
	return withExitCode(exitBlocked, fmt.Errorf("size %s is unavailable in %s, check the placements in 'ankra box list -o json'", input.Size, input.Zone))
}

func runBoxFork(ctx context.Context, cmd *cobra.Command, args []string) (any, error) {
	name, count := mustFlagString(cmd, "name"), mustFlagInt(cmd, "count")
	if err := validateBoxName(name); err != nil {
		return nil, err
	}
	if count < 1 || count > 5 {
		return nil, boxUsageError("--count must be between 1 and 5")
	}
	if count > 1 && len(name) > 37 {
		return nil, boxUsageError("use at most 37 characters in --name for numbered copies")
	}
	key, err := boxKey(cmd)
	if err != nil {
		return nil, err
	}
	source, err := resolveBox(ctx, args[0])
	if err != nil {
		return nil, err
	}
	_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "Each copy will include any saved secrets. Published ports are not copied.")
	return apiClient.ForkBox(ctx, source.ID, name, count, key)
}

func boxSettings(cmd *cobra.Command) (client.BoxChange, error) {
	var change client.BoxChange
	if cmd.Flags().Changed("pause-after") {
		raw := mustFlagString(cmd, "pause-after")
		minutes := 0
		if raw != "never" {
			duration, err := time.ParseDuration(raw)
			if err != nil || duration < 5*time.Minute || duration > 240*time.Minute || duration%time.Minute != 0 {
				return change, boxUsageError("set --pause-after to 5m through 240m in whole minutes, or never")
			}
			minutes = int(duration / time.Minute)
		}
		change.IdleMinutes = &minutes
	}
	if cmd.Flags().Changed("wake-on-connect") {
		wake := mustFlagBool(cmd, "wake-on-connect")
		change.WakeOnConnect = &wake
	}
	if cmd.Flags().Changed("reach") {
		change.Reach = mustFlagString(cmd, "reach")
		switch change.Reach {
		case "internet", "none":
		case "private_network":
			network, err := uuid.Parse(mustFlagString(cmd, "network-id"))
			if err != nil || network == uuid.Nil {
				return change, boxUsageError("supply a valid --network-id for private_network")
			}
			change.NetworkID = network
		default:
			return change, boxUsageError("--reach must be internet, none or private_network")
		}
	}
	if cmd.Flags().Changed("network-id") && change.Reach != "private_network" {
		return change, boxUsageError("--network-id needs --reach private_network")
	}
	return change, nil
}

func runBoxUpdate(ctx context.Context, cmd *cobra.Command, args []string) (any, error) {
	change, err := boxSettings(cmd)
	if err != nil {
		return nil, err
	}
	size := mustFlagString(cmd, "size")
	if cmd.Flags().Changed("size") {
		if err := boxSize(size); err != nil {
			return nil, err
		}
	}
	settingsChanged := change != (client.BoxChange{})
	if !settingsChanged && size == "" {
		return nil, boxUsageError("choose a setting or size to update")
	}
	b, err := resolveBox(ctx, args[0])
	if err != nil {
		return nil, err
	}
	if settingsChanged {
		changed, err := apiClient.UpdateBox(ctx, b.ID, change)
		if err != nil || size == "" || changed.Box.Size == size {
			return changed, err
		}
	}
	if !settingsChanged && size == b.Size && cmd.Name() == "update" {
		return apiClient.GetBox(ctx, b.ID)
	}
	resized, err := apiClient.ResizeBox(ctx, b.ID, size)
	if err != nil && settingsChanged {
		// Exit 8 promises that nothing changed. The settings have already
		// been saved, and a lost response leaves the resize outcome unknown.
		return nil, withExitCode(exitError, fmt.Errorf("settings saved but resize could not be confirmed, check 'ankra box get %s': %v", b.Name, err))
	}
	return resized, err
}
