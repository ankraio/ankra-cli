package cmd

import (
	"errors"
	"strings"
	"testing"

	"ankra/internal/client"
)

// managedNodeMock answers a scripted node listing and records restarts and
// console reads.
type managedNodeMock struct {
	nodes          []client.ManagedClusterNode
	listCalls      int
	restartedNodes []string
	restartError   error
	consoleNodes   []string
}

func (m *managedNodeMock) ListManagedClusterNodes(provider client.ManagedK8sProvider, clusterID string) (*client.ManagedClusterNodesResponse, error) {
	m.listCalls++
	return &client.ManagedClusterNodesResponse{ClusterID: clusterID, Nodes: m.nodes}, nil
}

func (m *managedNodeMock) RestartManagedClusterNode(provider client.ManagedK8sProvider, clusterID string, nodeName string) (*client.ManagedClusterNodeRestartResponse, error) {
	m.restartedNodes = append(m.restartedNodes, nodeName)
	if m.restartError != nil {
		return nil, m.restartError
	}
	return &client.ManagedClusterNodeRestartResponse{ClusterID: clusterID, NodeName: nodeName, ServerID: "s-1",
		ProviderOperationID: "op-1", Status: "restarting"}, nil
}

func (m *managedNodeMock) GetManagedClusterNodeConsole(provider client.ManagedK8sProvider, clusterID string, nodeName string) (*client.ManagedClusterNodeConsoleResponse, error) {
	m.consoleNodes = append(m.consoleNodes, nodeName)
	return &client.ManagedClusterNodeConsoleResponse{ClusterID: clusterID, NodeName: nodeName, Console: "kernel: ok"}, nil
}

func resetManagedNodeFlags(t *testing.T) {
	resetConfirmFlag(t, managedNodeListCmd, managedNodeRestartCmd, managedNodeConsoleCmd)
}

func TestManagedNodeRestart_DeclinedPromptRestartsNothing(t *testing.T) {
	mock := &managedNodeMock{nodes: []client.ManagedClusterNode{{NodeName: "datum-dev", ServerID: "s-1"}}}
	resetManagedNodeFlags(t)
	_, runError := runWithInput(t, mock, "n\n", "cluster", "managed", "node", "restart", testClusterID)
	if !errors.Is(runError, errCancelled) {
		t.Fatalf("a declined prompt must cancel, got %v", runError)
	}
	if len(mock.restartedNodes) != 0 {
		t.Fatalf("restarted %v after the prompt was declined", mock.restartedNodes)
	}
}

func TestManagedNodeRestart_TheOnlyNodeIsPickedAndYesSkipsThePrompt(t *testing.T) {
	mock := &managedNodeMock{nodes: []client.ManagedClusterNode{{NodeName: "datum-dev", ServerID: "s-1"}}}
	resetManagedNodeFlags(t)
	output := captureStdout(t, func() {
		if _, runError := runWithInput(t, mock, "", "cluster", "managed", "node", "restart", testClusterID, "--yes"); runError != nil {
			t.Fatalf("execute failed: %v", runError)
		}
	})
	if len(mock.restartedNodes) != 1 || mock.restartedNodes[0] != "datum-dev" {
		t.Fatalf("restarted %v, want [datum-dev]", mock.restartedNodes)
	}
	if !strings.Contains(output, "Node restart initiated.") || !strings.Contains(output, "op-1") {
		t.Fatalf("unexpected output:\n%s", output)
	}
}

func TestManagedNodeRestart_SeveralNodesNeedNode(t *testing.T) {
	mock := &managedNodeMock{nodes: []client.ManagedClusterNode{{NodeName: "a"}, {NodeName: "b"}}}
	resetManagedNodeFlags(t)
	_, runError := runWithInput(t, mock, "", "cluster", "managed", "node", "restart", testClusterID, "--yes")
	if runError == nil || !strings.Contains(runError.Error(), "name one with --node (a, b)") {
		t.Fatalf("expected a usage error naming the nodes, got %v", runError)
	}
	if len(mock.restartedNodes) != 0 {
		t.Fatalf("restarted %v without a node name", mock.restartedNodes)
	}
}

func TestManagedNodeRestart_NamedNodeSkipsTheListing(t *testing.T) {
	mock := &managedNodeMock{}
	resetManagedNodeFlags(t)
	captureStdout(t, func() {
		if _, runError := runWithInput(t, mock, "y\n", "cluster", "managed", "node", "restart", testClusterID, "--node", "worker-a"); runError != nil {
			t.Fatalf("execute failed: %v", runError)
		}
	})
	if mock.listCalls != 0 || len(mock.restartedNodes) != 1 || mock.restartedNodes[0] != "worker-a" {
		t.Fatalf("list calls %d, restarted %v", mock.listCalls, mock.restartedNodes)
	}
}

func TestManagedNodeConsole_PrintsTheConsole(t *testing.T) {
	mock := &managedNodeMock{}
	resetManagedNodeFlags(t)
	output := captureStdout(t, func() {
		if _, runError := runWithInput(t, mock, "", "cluster", "managed", "node", "console", testClusterID, "--node", "worker-a"); runError != nil {
			t.Fatalf("execute failed: %v", runError)
		}
	})
	if output != "kernel: ok\n" {
		t.Fatalf("output = %q", output)
	}
}

func TestManagedNodeReadiness_UnknownIsNotNo(t *testing.T) {
	isReady, isNotReady := true, false
	if managedNodeReadiness(nil) != "unknown" || managedNodeReadiness(&isReady) != "yes" || managedNodeReadiness(&isNotReady) != "no" {
		t.Fatal("readiness must read unknown, yes and no")
	}
}
