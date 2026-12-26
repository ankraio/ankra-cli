package cmd

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"ankra/internal/client"
)

const (
	// creationEstimateTimeout bounds the read, so a slow answer never holds
	// the create that follows it for long.
	creationEstimateTimeout = 5 * time.Second

	defaultCreateDistribution      = "kubeadm"
	defaultCreateControlPlaneCount = 1
)

// printCreationEstimate says, before a self-managed cluster is created, how
// long clusters of the same shape took to set up. It is a courtesy line on
// stderr: a shape it cannot describe, a failed read and a platform without the
// route all print nothing, and the create goes ahead.
func printCreationEstimate(command *cobra.Command, createRequest any) {
	shape, isKnown := creationShapeOf(createRequest)
	if !isKnown {
		return
	}
	parent := command.Context()
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, creationEstimateTimeout)
	defer cancel()
	estimate, readError := apiClient.GetClusterCreationEstimate(ctx, shape)
	if readError != nil || estimate == nil {
		return
	}
	if line := creationEstimateLine(estimate); line != "" {
		_, _ = fmt.Fprintln(command.ErrOrStderr(), line)
	}
}

func creationEstimateLine(estimate *client.ClusterCreationEstimate) string {
	switch {
	case estimate.Status == "insufficient_history":
		return "Setup time: no history yet for this shape."
	case estimate.Status != "available" || estimate.TypicalSeconds == nil:
		return ""
	}
	line := fmt.Sprintf("Setup time: usually about %s", minutesText(*estimate.TypicalSeconds))
	if estimate.SlowSeconds != nil && minutesText(*estimate.SlowSeconds) != minutesText(*estimate.TypicalSeconds) {
		line += fmt.Sprintf(", up to %s when it is slow", minutesText(*estimate.SlowSeconds))
	}
	return line + "."
}

func minutesText(seconds int) string {
	minutes := max(1, (seconds+30)/60)
	return fmt.Sprintf("%d %s", minutes, pluralise(minutes, "minute", "minutes"))
}

// creationWorkers is the worker pool of a create: the default pool, or the
// node groups that replace it.
type creationWorkers struct {
	count        int
	instanceType string
	isMixed      bool
}

func (workers *creationWorkers) add(instanceType string, count int) {
	if count <= 0 {
		return
	}
	if workers.count > 0 && workers.instanceType != instanceType {
		workers.isMixed = true
	}
	workers.count += count
	workers.instanceType = instanceType
}

func defaultPoolWorkers(count int, instanceType string) creationWorkers {
	var workers creationWorkers
	workers.add(instanceType, count)
	return workers
}

func optionalPoolWorkers(count *int, instanceType string) creationWorkers {
	if count == nil {
		return defaultPoolWorkers(defaultCreateWorkerCount, instanceType)
	}
	return defaultPoolWorkers(*count, instanceType)
}

func workersWithGroups(defaultPool creationWorkers, groups []client.AddNodeGroupRequest) creationWorkers {
	if len(groups) == 0 {
		return defaultPool
	}
	var workers creationWorkers
	for _, group := range groups {
		workers.add(group.InstanceType, group.Count)
	}
	return workers
}

func workersWithCreateGroups(defaultPool creationWorkers, groups []client.CreateNodeGroupRequest) creationWorkers {
	if len(groups) == 0 {
		return defaultPool
	}
	var workers creationWorkers
	for _, group := range groups {
		workers.add(group.InstanceType, group.Count)
	}
	return workers
}

func morpheusWorkers(request client.CreateMorpheusClusterRequest) creationWorkers {
	if len(request.NodeGroups) == 0 {
		return defaultPoolWorkers(request.WorkerCount, strconv.FormatInt(request.WorkerPlanID, 10))
	}
	var workers creationWorkers
	for _, group := range request.NodeGroups {
		workers.add(strconv.FormatInt(group.PlanID, 10), group.Count)
	}
	return workers
}

// creationShapeOf describes a create request to the estimate. It answers false
// when the platform would refuse or misjudge the shape: a size left for the
// platform to choose, or workers of several sizes.
func creationShapeOf(createRequest any) (client.ClusterCreationShape, bool) {
	var shape client.ClusterCreationShape
	var workers creationWorkers
	switch request := createRequest.(type) {
	case client.CreateHetznerClusterRequest:
		shape = client.ClusterCreationShape{Provider: "hetzner", Location: request.Location, Distribution: request.Distribution,
			ControlPlaneCount: request.ControlPlaneCount, ControlPlaneType: request.ControlPlaneServerType}
		workers = workersWithCreateGroups(defaultPoolWorkers(request.WorkerCount, request.WorkerServerType), request.NodeGroups)
	case client.CreateOvhClusterRequest:
		shape = client.ClusterCreationShape{Provider: "ovh", Location: request.Region, Distribution: request.Distribution,
			ControlPlaneCount: request.ControlPlaneCount, ControlPlaneType: request.ControlPlaneFlavorID}
		workers = workersWithGroups(defaultPoolWorkers(request.WorkerCount, request.WorkerFlavorID), request.NodeGroups)
	case client.CreateUpcloudClusterRequest:
		shape = client.ClusterCreationShape{Provider: "upcloud", Location: request.Zone, Distribution: request.Distribution,
			ControlPlaneCount: request.ControlPlaneCount, ControlPlaneType: request.ControlPlanePlan}
		workers = workersWithGroups(defaultPoolWorkers(request.WorkerCount, request.WorkerPlan), request.NodeGroups)
	case client.CreateDigitaloceanClusterRequest:
		shape = client.ClusterCreationShape{Provider: "digitalocean", Location: request.Region, Distribution: request.Distribution,
			ControlPlaneCount: request.ControlPlaneCount, ControlPlaneType: request.ControlPlaneSize}
		workers = workersWithGroups(defaultPoolWorkers(request.WorkerCount, request.WorkerSize), request.NodeGroups)
	case client.CreateScalewayClusterRequest:
		shape = client.ClusterCreationShape{Provider: "scaleway", Location: request.Zone, Distribution: request.Distribution,
			ControlPlaneCount: request.ControlPlaneCount, ControlPlaneType: request.ControlPlaneType}
		workers = workersWithGroups(optionalPoolWorkers(request.WorkerCount, request.WorkerType), request.NodeGroups)
	case client.CreateAnkraCloudClusterRequest:
		shape = client.ClusterCreationShape{Provider: "ankracloud", Location: request.Zone, Distribution: request.Distribution,
			ControlPlaneCount: request.ControlPlaneCount, ControlPlaneType: request.ControlPlanePlan}
		workers = workersWithGroups(optionalPoolWorkers(request.WorkerCount, request.WorkerPlan), request.NodeGroups)
	case client.CreateAwsClusterRequest:
		shape = client.ClusterCreationShape{Provider: "aws", Location: request.Region, Distribution: request.Distribution,
			ControlPlaneCount: request.ControlPlaneCount, ControlPlaneType: request.ControlPlaneType}
		workers = workersWithGroups(optionalPoolWorkers(request.WorkerCount, request.WorkerType), request.NodeGroups)
	case client.CreateProxmoxClusterRequest:
		shape = client.ClusterCreationShape{Provider: "proxmox", Location: request.Node, Distribution: request.Distribution,
			ControlPlaneCount: request.ControlPlaneCount, ControlPlaneType: request.ControlPlaneInstanceType}
		workers = workersWithCreateGroups(defaultPoolWorkers(request.WorkerCount, request.WorkerInstanceType), request.NodeGroups)
	case client.CreateMorpheusClusterRequest:
		shape = client.ClusterCreationShape{Provider: "morpheus", Location: strconv.FormatInt(request.CloudID, 10), Distribution: request.Distribution,
			ControlPlaneCount: request.ControlPlaneCount, ControlPlaneType: strconv.FormatInt(request.ControlPlanePlanID, 10)}
		workers = morpheusWorkers(request)
	default:
		return shape, false
	}
	if shape.Distribution == "" {
		shape.Distribution = defaultCreateDistribution
	}
	if shape.ControlPlaneCount == 0 {
		shape.ControlPlaneCount = defaultCreateControlPlaneCount
	}
	shape.WorkerCount = workers.count
	shape.WorkerType = workers.instanceType
	isDescribed := shape.Location != "" && shape.ControlPlaneType != "" && (workers.count == 0 || workers.instanceType != "")
	return shape, isDescribed && !workers.isMixed
}
