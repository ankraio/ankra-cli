package cmd

import (
	"context"
	"fmt"
	"strconv"

	"ankra/internal/client"

	"github.com/google/uuid"
	"github.com/spf13/cobra"
)

func addBoxPorts() {
	ports := &cobra.Command{Use: "port", Short: "Manage web addresses for a box", Example: "  ankra box port list checkout"}
	boxCmd.AddCommand(ports)
	boxLeaf(ports, "list <box>", "Show published ports, addresses and who can open them", "port list checkout", onBox(func(ctx context.Context, id uuid.UUID) (any, error) {
		return apiClient.ListBoxPorts(ctx, id)
	}))
	publish := boxLeaf(ports, "publish <box> <port>", "Publish a web address for your organisation", "port publish checkout 3000\n  ankra box port publish checkout 8080 --everyone", runBoxPublish)
	publish.Flags().Bool("everyone", false, "Allow anyone on the internet to open this address without signing in")
	unpublish := boxLeaf(ports, "unpublish <box> <port>", "Remove a published web address", "port unpublish checkout 3000", runBoxUnpublish)
	unpublish.Flags().Bool("yes", false, "Skip the confirmation prompt")
}

func boxPortTarget(ctx context.Context, args []string) (client.Box, int, error) {
	port, err := strconv.Atoi(args[1])
	if err != nil || port < 1 || port > 65535 {
		return client.Box{}, 0, boxUsageError("choose a port from 1 to 65535")
	}
	box, err := resolveBox(ctx, args[0])
	return box, port, err
}

func runBoxPublish(ctx context.Context, cmd *cobra.Command, args []string) (any, error) {
	box, port, err := boxPortTarget(ctx, args)
	if err != nil {
		return nil, err
	}
	access := "organisation"
	if mustFlagBool(cmd, "everyone") {
		access = "everyone"
	}
	return apiClient.PublishBoxPort(ctx, box.ID, port, access)
}

// The DELETE response has no body. Give scripts a receipt only on success.
type unpublishedBoxPort struct {
	Box         string `json:"box" yaml:"box"`
	Port        int    `json:"port" yaml:"port"`
	Unpublished bool   `json:"unpublished" yaml:"unpublished"`
}

func runBoxUnpublish(ctx context.Context, cmd *cobra.Command, args []string) (any, error) {
	box, port, err := boxPortTarget(ctx, args)
	if err != nil {
		return nil, err
	}
	confirmation := boxConfirmation{
		box: box, checkCommand: "port list",
		question: fmt.Sprintf("Remove the address for port %d of box %q?", port, box.Name),
	}
	return confirmation.apply(cmd, func(ctx context.Context) (any, error) {
		if err := apiClient.UnpublishBoxPort(ctx, box.ID, port); err != nil {
			return nil, err
		}
		return unpublishedBoxPort{Box: box.Name, Port: port, Unpublished: true}, nil
	})
}
