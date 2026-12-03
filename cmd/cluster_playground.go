package cmd

import (
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"

	"ankra/internal/client"

	"github.com/spf13/cobra"
)

var clusterPlaygroundCmd = &cobra.Command{
	Use:   "playground",
	Short: "Create, inspect and destroy your organisation's playground",
	Long: "The playground is a real, writable Kubernetes cluster Ankra creates for your organisation " +
		"on Ankra Cloud, with the Ankra agent already installed. Every organisation may hold one. " +
		"With a payment method on the organisation's Ankra Cloud account, Ankra Cloud bills the " +
		"playground to that account. Without one, the account gets a free trial while Ankra Cloud " +
		"still offers it one, and Ankra Cloud deletes the trial when it ends unless a payment method " +
		"is added first.",
}

var clusterPlaygroundCreateSize string

var clusterPlaygroundCreateCmd = &cobra.Command{
	Use:   "create",
	Short: "Create your organisation's playground",
	Long: "Create the organisation's playground on Ankra Cloud, at the size " +
		"`ankra cluster playground plans` lists. Provisioning runs in the background: poll " +
		"`ankra cluster playground status <cluster_id>` until the phase reaches ready.",
	RunE: func(cmd *cobra.Command, args []string) error {
		result, err := apiClient.CreatePlayground(clusterPlaygroundCreateSize)
		if err != nil {
			return fmt.Errorf("creating the playground: %w", err)
		}
		fmt.Printf("Playground created.\n")
		fmt.Printf("  Cluster ID: %s\n", result.ClusterID)
		fmt.Printf("\nProvisioning takes a couple of minutes. Follow it with:\n")
		fmt.Printf("  ankra cluster playground status %s\n", result.ClusterID)
		return nil
	},
}

var clusterPlaygroundPlansCmd = &cobra.Command{
	Use:   "plans",
	Short: "List the playground sizes you can order",
	Long: "List the size a new playground is created at; create it with " +
		"`ankra cluster playground create`. The sizes an existing playground can move to are " +
		"Ankra Cloud plans this list does not show: `ankra cluster playground resize` names them " +
		"when it refuses a size.",
	RunE: func(cmd *cobra.Command, args []string) error {
		catalog, err := apiClient.ListPlaygroundPlans()
		if err != nil {
			return fmt.Errorf("listing the playground plans: %w", err)
		}
		writer := cmd.OutOrStdout()
		for _, plan := range catalog.Plans {
			price := "free"
			if plan.PriceMonthlyCents > 0 {
				price = fmt.Sprintf("%s%.2f/mo", currencySymbol(plan.Currency), float64(plan.PriceMonthlyCents)/100)
			}
			availability := ""
			if !plan.Available {
				availability = "  (at capacity right now)"
			}
			_, _ = fmt.Fprintf(writer, "%-8s  %2d vCPU / %2.0f GB RAM / %3d GB storage  %10s%s\n",
				plan.ID, plan.Vcpus, plan.MemoryGB, plan.StorageGB, price, availability)
		}
		_, _ = fmt.Fprintf(writer, "\nCreate one with: ankra cluster playground create --size <id>\n")
		return nil
	},
}

var clusterPlaygroundResizeSize string
var clusterPlaygroundResizeDisk int

var clusterPlaygroundResizeCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "resize <cluster_id|name>",
	Short: "Move a playground to another Ankra Cloud plan, or grow its disk",
	Long: "Move the playground to another Ankra Cloud plan in place. For a playground that runs on " +
		"an Ankra Cloud dev cluster, Ankra Cloud stops its server, moves it to the new plan and " +
		"starts it again, so nothing on the playground answers for a few minutes (Ankra Cloud " +
		"allows up to 30). The server's disk grows to the new plan's disk with it. A playground that " +
		"runs on Ankra Cloud Kubernetes cannot be resized yet, " +
		"and the command says so. `ankra cluster playground status` shows which one a playground " +
		"runs on. Ankra Cloud bills the new plan to your Ankra Cloud account from the change. A plan " +
		"the playground cannot move to is refused with the plans it can. A free trial keeps its " +
		"size: add a payment method to your Ankra Cloud account and it becomes an ordinary " +
		"playground you can resize. Requires permission to manage the organisation's billing.\n\n" +
		"--disk <GB> instead of --size grows the playground's disk without changing its plan, for a " +
		"node that runs short of storage (pods evicted under disk pressure). Ankra Cloud grows the disk " +
		"while the playground runs, then restarts its server so the node sees the new size; nothing on " +
		"the playground answers for that restart, usually a minute. The disk only grows, and Ankra " +
		"Cloud bills the disk beyond what the plan includes to your Ankra Cloud account.",
	Example: "  ankra cluster playground resize my-playground --size starter-8c-16g\n" +
		"  ankra cluster playground resize my-playground --disk 160",
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		isDisk := cmd.Flags().Changed("disk")
		switch {
		case isDisk && clusterPlaygroundResizeSize != "":
			return withExitCode(exitUsage, fmt.Errorf("give --size or --disk, not both: a plan change already grows the disk to the new plan's disk"))
		case isDisk && clusterPlaygroundResizeDisk <= 0:
			return withExitCode(exitUsage, fmt.Errorf("--disk must be a whole number of GB larger than the playground's disk"))
		case !isDisk && clusterPlaygroundResizeSize == "":
			return fmt.Errorf("--size is required: name the Ankra Cloud plan to move to; " +
				"a plan this playground cannot move to is refused with the plans it can. " +
				"--disk <GB> grows the disk without changing the plan")
		}
		clusterID, err := resolveClusterArg(args[0])
		if err != nil {
			return err
		}
		writer := cmd.OutOrStdout()
		if isDisk {
			result, diskError := apiClient.ResizePlaygroundDisk(clusterID, clusterPlaygroundResizeDisk)
			if diskError != nil {
				return fmt.Errorf("growing the playground's disk: %w", diskError)
			}
			return printPlaygroundDiskGrowth(writer, result, clusterPlaygroundResizeDisk)
		}
		result, err := apiClient.ResizePlayground(clusterID, clusterPlaygroundResizeSize)
		if err != nil {
			return fmt.Errorf("resizing the playground: %w", err)
		}
		_, _ = fmt.Fprintf(writer, "Playground resize started: %s\n", playgroundResizeRestart(readPlaygroundShape(clusterID)))
		_, _ = fmt.Fprintf(writer, "  Cluster ID: %s\n", result.ClusterID)
		_, _ = fmt.Fprintf(writer, "  Size:       %s (%d vCPU / %.0f GB)\n",
			result.Plan.DisplayName, result.Plan.Vcpus, result.Plan.MemoryGB)
		if result.Plan.PriceMonthlyCents > 0 {
			_, _ = fmt.Fprintf(writer, "  Price:      %s%.2f/mo (Ankra Cloud bills it to your Ankra Cloud account from the change)\n",
				currencySymbol(result.Plan.Currency), float64(result.Plan.PriceMonthlyCents)/100)
		}
		return nil
	},
})

// errPlaygroundDiskGrowthUnconfirmed is a resize answer without the disk
// growth: a platform that does not know --disk read the ask as something
// else, so nothing says the disk grows.
var errPlaygroundDiskGrowthUnconfirmed = errors.New("the platform did not confirm the disk growth; " +
	"check `ankra cluster playground status` before trying again, and update the platform if it does not know --disk")

// printPlaygroundDiskGrowth prints a started disk growth, and refuses an
// answer that does not carry one to the size asked for.
func printPlaygroundDiskGrowth(writer io.Writer, result *client.ResizePlaygroundResult, requestedGB int) error {
	if result == nil || result.Disk == nil || result.Disk.ToGB != requestedGB {
		return errPlaygroundDiskGrowthUnconfirmed
	}
	_, _ = fmt.Fprintf(writer, "Playground disk growth started: Ankra Cloud grows the disk, then restarts the server so the node sees the new size.\n")
	_, _ = fmt.Fprintf(writer, "  Cluster ID: %s\n", result.ClusterID)
	if result.Disk.FromGB > 0 {
		_, _ = fmt.Fprintf(writer, "  Disk:       %d GB to %d GB\n", result.Disk.FromGB, result.Disk.ToGB)
	} else {
		_, _ = fmt.Fprintf(writer, "  Disk:       to %d GB\n", result.Disk.ToGB)
	}
	if result.Disk.OperationID != "" {
		_, _ = fmt.Fprintf(writer, "  Operation:  %s (Ankra Cloud)\n", result.Disk.OperationID)
	}
	_, _ = fmt.Fprintf(writer, "  Billing:    Ankra Cloud bills the disk beyond what the plan includes to your Ankra Cloud account\n")
	return nil
}

// readPlaygroundShape answers what the playground runs on, "" when the
// status cannot be read or does not say.
func readPlaygroundShape(clusterID string) string {
	status, statusError := apiClient.GetPlaygroundStatus(clusterID)
	if statusError != nil || status == nil || status.Shape == nil {
		return ""
	}
	return *status.Shape
}

// playgroundResizeRestart says what a resize does to a playground of shape
// while it runs. A shape the platform did not name is a dev cluster, the
// shape every playground had before Ankra Cloud Kubernetes ones.
func playgroundResizeRestart(shape string) string {
	if shape == client.PlaygroundShapeManaged {
		return "Ankra Cloud moves the playground's node to the new plan, and what runs on it restarts."
	}
	return "Ankra Cloud restarts the server on the new plan."
}

// playgroundShapeLabel names what a playground runs on, "" for a shape this
// CLI does not know.
func playgroundShapeLabel(shape string) string {
	switch shape {
	case client.PlaygroundShapeDevCluster:
		return "Ankra Cloud dev cluster (one server)"
	case client.PlaygroundShapeManaged:
		return "Ankra Cloud Kubernetes"
	default:
		return ""
	}
}

// isPlaygroundStarting reports a phase before the playground is ready, when
// how long a start usually takes is worth saying.
func isPlaygroundStarting(phase string) bool {
	return phase == "pending" || phase == "provisioning" || phase == "agent_installing"
}

// formatUsualStart renders how long a start usually takes, to the nearest
// half minute: "usually about 2.5 minutes from order".
func formatUsualStart(seconds int) string {
	minutes := strconv.FormatFloat(math.Max(1, math.Round(float64(seconds)/30)/2), 'f', -1, 64)
	if minutes == "1" {
		return "usually about 1 minute from order"
	}
	return "usually about " + minutes + " minutes from order"
}

// currencySymbol renders the catalog's currency for terminal output.
func currencySymbol(currency string) string {
	switch currency {
	case "eur":
		return "€"
	case "usd":
		return "$"
	case "gbp":
		return "£"
	default:
		return currency + " "
	}
}

var clusterPlaygroundStatusCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "status <cluster_id|name>",
	Short: "Show the provisioning phase of a playground",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, err := resolveClusterArg(args[0])
		if err != nil {
			return err
		}
		status, err := apiClient.GetPlaygroundStatus(clusterID)
		if err != nil {
			return fmt.Errorf("reading the playground status: %w", err)
		}
		if handled, renderError := renderStructured(cmd, status); handled || renderError != nil {
			return renderError
		}
		fmt.Printf("Cluster ID: %s\n", status.ClusterID)
		fmt.Printf("Phase:      %s\n", status.Phase)
		if status.Shape != nil {
			if label := playgroundShapeLabel(*status.Shape); label != "" {
				fmt.Printf("Runs on:    %s\n", label)
			}
		}
		if status.ExpectedReadySeconds != nil && *status.ExpectedReadySeconds > 0 && isPlaygroundStarting(status.Phase) {
			fmt.Printf("Ready in:   %s\n", formatUsualStart(*status.ExpectedReadySeconds))
		}
		if status.Plan != nil {
			memory := status.Plan.MemoryGB
			memoryLabel := fmt.Sprintf("%.0f", memory)
			if memory != float64(int(memory)) {
				memoryLabel = fmt.Sprintf("%.1f", memory)
			}
			fmt.Printf("Size:       %s (%d vCPU / %s GB)\n", status.Plan.DisplayName, status.Plan.Vcpus, memoryLabel)
			if status.Plan.PriceMonthlyCents > 0 {
				fmt.Printf("Price:      %s%.2f/mo\n", currencySymbol(status.Plan.Currency),
					float64(status.Plan.PriceMonthlyCents)/100)
			}
		}
		// A paid order does not idle-expire; showing its expires_at would
		// promise a teardown the platform never performs.
		isPaidOrder := status.Plan != nil && status.Plan.OrderedAt != nil
		if expiry := formatPlaygroundDeadline(status.ExpiresAt, time.Now()); expiry != "" && !isPaidOrder {
			fmt.Printf("Expires at: %s\n", expiry)
		}
		if status.IsTrial && status.TrialExpiresAt != nil {
			if trialEnd := formatPlaygroundDeadline(*status.TrialExpiresAt, time.Now()); trialEnd != "" {
				fmt.Printf("Trial ends: %s\n", trialEnd)
			}
		}
		if status.StatusMessage != nil && *status.StatusMessage != "" {
			fmt.Printf("Message:    %s\n", *status.StatusMessage)
		}
		return nil
	},
})

// formatPlaygroundDeadline renders a playground deadline with the time left
// on it, "" when the API sent none so the caller omits the line instead of
// printing an empty label (an Ankra Cloud playground has no idle expiry).
// An unparseable timestamp is printed as it arrived rather than swallowed.
func formatPlaygroundDeadline(timestamp string, now time.Time) string {
	timestamp = strings.TrimSpace(timestamp)
	if timestamp == "" {
		return ""
	}
	deadline, parseError := time.Parse(time.RFC3339, timestamp)
	if parseError != nil {
		return timestamp
	}
	remaining := deadline.Sub(now)
	if remaining <= 0 {
		return timestamp + " (expired)"
	}
	return timestamp + " (in " + formatRemaining(remaining) + ")"
}

// formatRemaining renders a positive duration to the two largest units a
// reader plans around: days and hours, hours and minutes, or minutes.
func formatRemaining(remaining time.Duration) string {
	totalMinutes := int(remaining.Minutes())
	days := totalMinutes / (24 * 60)
	hours := (totalMinutes / 60) % 24
	minutes := totalMinutes % 60
	switch {
	case days > 0:
		return fmt.Sprintf("%dd %dh", days, hours)
	case hours > 0:
		return fmt.Sprintf("%dh %dm", hours, minutes)
	case minutes > 0:
		return fmt.Sprintf("%dm", minutes)
	default:
		return "under a minute"
	}
}

var clusterPlaygroundDestroyCmd = withClusterArgument(clusterMustBeNamed, &cobra.Command{
	Use:   "destroy <cluster_id|name>",
	Short: "Destroy your organisation's playground",
	Long: "Tear the organisation's playground down. Everything deployed in it, including its " +
		"storage, is deleted and cannot be recovered, so the command asks first; pass --yes to " +
		"skip the prompt in scripts. Teardown runs in the background: poll " +
		"`ankra cluster playground status <cluster_id>` until the phase reaches removed.\n\n" +
		"This is also how a refused `ankra org domain set` is cleared. A playground publishes a " +
		"wildcard DNS record in the organisation's zone, and that record is reconciled rather " +
		"than written once - deleting it with `ankra org dns delete` only lasts until the " +
		"provisioner's next pass. Destroying the environment is what removes it for good.",
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		clusterID, err := resolveClusterArg(args[0])
		if err != nil {
			return err
		}
		yes, _ := cmd.Flags().GetBool("yes")
		// A name resolves to an id before the request; the prompt names both
		// so what the user confirms is the cluster the API is asked to destroy.
		target := clusterTarget(args[0], clusterID)
		// The prompt goes to stderr so `-o json` keeps stdout parseable.
		if err := confirmPrompt(cmd.InOrStdin(), cmd.ErrOrStderr(),
			fmt.Sprintf("Destroy playground %s? Everything deployed in it, including its storage, "+
				"is deleted and cannot be recovered. [y/N]: ", target),
			yes); err != nil {
			return err
		}
		result, err := apiClient.DestroyPlayground(clusterID)
		if err != nil {
			return fmt.Errorf("destroying the playground: %w", err)
		}
		if handled, renderError := renderStructured(cmd, result); handled || renderError != nil {
			return renderError
		}
		// cmd.OutOrStdout() rather than fmt.Printf: the destroy verb is the
		// one this group's output is asserted on, and a bare Printf writes
		// past the writer a test sets.
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Cluster ID: %s\n", result.ClusterID)
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Phase:      %s\n", result.Phase)
		return nil
	},
})

func init() {
	clusterPlaygroundCreateCmd.Flags().StringVar(&clusterPlaygroundCreateSize, "size", "",
		"size to create at (default: the size 'ankra cluster playground plans' lists)")
	clusterPlaygroundResizeCmd.Flags().StringVar(&clusterPlaygroundResizeSize, "size", "",
		"the Ankra Cloud plan to move to, for example starter-4c-8g")
	clusterPlaygroundResizeCmd.Flags().IntVar(&clusterPlaygroundResizeDisk, "disk", 0,
		"grow the playground's disk to this many GB without changing its plan, for example 160")
	clusterPlaygroundDestroyCmd.Flags().Bool("yes", false, "Skip the confirmation prompt")
	registerStructuredOutputFlags(clusterPlaygroundStatusCmd, clusterPlaygroundDestroyCmd)
	clusterPlaygroundCmd.AddCommand(clusterPlaygroundCreateCmd)
	clusterPlaygroundCmd.AddCommand(clusterPlaygroundPlansCmd)
	clusterPlaygroundCmd.AddCommand(clusterPlaygroundResizeCmd)
	clusterPlaygroundCmd.AddCommand(clusterPlaygroundStatusCmd)
	clusterPlaygroundCmd.AddCommand(clusterPlaygroundDestroyCmd)
	clusterCmd.AddCommand(clusterPlaygroundCmd)
}
