package cmd

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"
)

// maxAnkraCloudDiskGibibytes mirrors the platform's upper bound on a server
// root disk; checking client-side turns a round-trip rejection into an
// immediate usage error. The floor (the plan's and the template's minimum)
// is the Cloud's to enforce.
const maxAnkraCloudDiskGibibytes = 4096

// ankraCloudDiskFlags are the per-role root disk flags `create` and
// `preflight` take.
var ankraCloudDiskFlags = []string{"bastion-disk-gib", "control-plane-disk-gib", "etcd-disk-gib", "worker-disk-gib"}

// ankraCloudDiskFlag reads a root disk size flag: zero when the flag was not
// set, so the request omits it and the plan's included disk applies, and a
// usage error for a set value outside 1..maxAnkraCloudDiskGibibytes.
func ankraCloudDiskFlag(cmd *cobra.Command, flagName string) (int, error) {
	if !cmd.Flags().Changed(flagName) {
		return 0, nil
	}
	diskGibibytes, readError := cmd.Flags().GetInt(flagName)
	if readError != nil {
		return 0, withExitCode(exitUsage, fmt.Errorf("reading --%s: %w", flagName, readError))
	}
	if diskGibibytes < 1 || diskGibibytes > maxAnkraCloudDiskGibibytes {
		return 0, withExitCode(exitUsage, fmt.Errorf("invalid --%s %d: must be between 1 and %d GiB",
			flagName, diskGibibytes, maxAnkraCloudDiskGibibytes))
	}
	return diskGibibytes, nil
}

// ankraCloudStorageTiers mirrors the storage tiers the platform accepts for
// a server root disk: local-nvme is the node's own disks, standard, maxiops
// and hdd are the zone's Ankra Storage (Ceph) tiers.
var ankraCloudStorageTiers = []string{"local-nvme", "standard", "maxiops", "hdd"}

// ankraCloudDiskTierFlags are the per-role root disk tier flags `create`
// and `preflight` take.
var ankraCloudDiskTierFlags = []string{"bastion-disk-tier", "control-plane-disk-tier", "etcd-disk-tier", "worker-disk-tier"}

// ankraCloudDiskTierUsage words the help of a role's root disk tier flag.
func ankraCloudDiskTierUsage(role string) string {
	return role + " root disk storage tier: local-nvme (the node's own disks), standard, maxiops or hdd " +
		"(the zone's Ankra Storage). Default: the zone's default tier"
}

// ankraCloudDiskTierFlag reads a root disk tier flag: "" when the flag was
// not set, so the request omits it and the zone's default tier applies, and
// a usage error for a value the platform does not accept.
func ankraCloudDiskTierFlag(cmd *cobra.Command, flagName string) (string, error) {
	if !cmd.Flags().Changed(flagName) {
		return "", nil
	}
	diskTier, readError := cmd.Flags().GetString(flagName)
	if readError != nil {
		return "", withExitCode(exitUsage, fmt.Errorf("reading --%s: %w", flagName, readError))
	}
	diskTier = strings.ToLower(strings.TrimSpace(diskTier))
	if !slices.Contains(ankraCloudStorageTiers, diskTier) {
		return "", withExitCode(exitUsage, fmt.Errorf("invalid --%s %q: must be one of %s",
			flagName, diskTier, strings.Join(ankraCloudStorageTiers, ", ")))
	}
	return diskTier, nil
}

// awsRootVolumeTypes mirrors the EBS volume types the platform accepts for a
// node group's root volume. io1 and io2 are not among them: they need a
// provisioned IOPS figure the request does not carry.
var awsRootVolumeTypes = []string{"gp3", "gp2"}

// minAwsRootVolumeGibibytes and maxAwsRootVolumeGibibytes mirror the
// platform's bounds for an AWS root volume, the same as the create's
// --root-volume-gib.
const (
	minAwsRootVolumeGibibytes = 20
	maxAwsRootVolumeGibibytes = 2000
)

// awsRootVolumeFlag reads an AWS root volume size flag: zero when the flag
// was not set, so the request omits it and the cluster's size applies, and a
// usage error for a set value outside the platform's bounds.
func awsRootVolumeFlag(cmd *cobra.Command, flagName string) (int, error) {
	if !cmd.Flags().Changed(flagName) {
		return 0, nil
	}
	diskGibibytes, readError := cmd.Flags().GetInt(flagName)
	if readError != nil {
		return 0, withExitCode(exitUsage, fmt.Errorf("reading --%s: %w", flagName, readError))
	}
	if diskGibibytes < minAwsRootVolumeGibibytes || diskGibibytes > maxAwsRootVolumeGibibytes {
		return 0, withExitCode(exitUsage, fmt.Errorf("invalid --%s %d: must be between %d and %d GiB on AWS clusters",
			flagName, diskGibibytes, minAwsRootVolumeGibibytes, maxAwsRootVolumeGibibytes))
	}
	return diskGibibytes, nil
}

// nodeGroupDiskFlags reads node-group add's root disk flags and refuses,
// before anything is sent, a flag the cluster's provider does not take and a
// value outside what it accepts: --disk-gib on Ankra Cloud and AWS,
// --disk-tier on Ankra Cloud, --disk-type on AWS. A flag left unset is zero.
func nodeGroupDiskFlags(cmd *cobra.Command, clusterID string, kind string) (diskGibibytes int, diskTier string, diskType string, flagError error) {
	if kind == "aws" {
		diskGibibytes, flagError = awsRootVolumeFlag(cmd, "disk-gib")
	} else {
		diskGibibytes, flagError = ankraCloudDiskFlag(cmd, "disk-gib")
	}
	if flagError != nil {
		return 0, "", "", flagError
	}
	diskTier, flagError = ankraCloudDiskTierFlag(cmd, "disk-tier")
	if flagError != nil {
		return 0, "", "", flagError
	}
	if cmd.Flags().Changed("disk-type") {
		diskType, _ = cmd.Flags().GetString("disk-type")
		diskType = strings.ToLower(strings.TrimSpace(diskType))
		if !slices.Contains(awsRootVolumeTypes, diskType) {
			return 0, "", "", withExitCode(exitUsage, fmt.Errorf("invalid --disk-type %q: must be one of %s",
				diskType, strings.Join(awsRootVolumeTypes, ", ")))
		}
	}
	switch kind {
	case "ankracloud":
		if diskType != "" {
			return 0, "", "", withExitCode(exitUsage, fmt.Errorf(
				"--disk-type is an AWS EBS volume type, supported only on AWS clusters; cluster %q is %s. "+
					"On Ankra Cloud choose --disk-tier", clusterID, kind))
		}
	case "aws":
		if diskTier != "" {
			return 0, "", "", withExitCode(exitUsage, fmt.Errorf(
				"--disk-tier is an Ankra Cloud storage tier, supported only on Ankra Cloud clusters; cluster %q is %s. "+
					"On AWS choose --disk-type", clusterID, kind))
		}
	default:
		if diskGibibytes > 0 || diskTier != "" || diskType != "" {
			return 0, "", "", withExitCode(exitUsage, fmt.Errorf(
				"--disk-gib, --disk-tier and --disk-type are supported only on Ankra Cloud and AWS clusters; cluster %q is %s",
				clusterID, kind))
		}
	}
	return diskGibibytes, diskTier, diskType, nil
}
