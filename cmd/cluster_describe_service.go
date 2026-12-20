package cmd

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/jedib0t/go-pretty/v6/text"
)

// endpointsSummaryLimit is how many addresses the endpoints listing prints
// before it counts the rest, the same cut kubectl makes.
const endpointsSummaryLimit = 3

// endpointAddress is one address of an Endpoints object, with the ports its
// subset serves it on and whether the cluster counts it ready.
type endpointAddress struct {
	ip      string
	ports   []endpointPort
	isReady bool
	target  string
}

// endpointPort is one port of an Endpoints subset: the number a pod is
// reached on, which is the Service's targetPort once resolved.
type endpointPort struct {
	name     string
	port     string
	protocol string
}

// isCoreService reports whether a resolved kind is the core v1 Service, as
// opposed to a custom resource that shares the name in another API group.
func isCoreService(kind k8sKind) bool {
	return kind.kind == "Service" && kind.group == ""
}

// fetchServiceEndpoints reads the Endpoints object the cluster keeps under a
// Service's own name. A Service with none (an ExternalName, or one with no
// selector that nothing filled in) answers nil and no reason. A read that
// failed answers the reason, so a list that could not be read is never shown
// as an empty one.
func fetchServiceEndpoints(clusterID string, namespace string, name string) (map[string]interface{}, string) {
	endpoints, _, readError := fetchSingleResource(clusterID, builtinK8sKinds["endpoints"], namespace, name, false)
	if readError == nil {
		return endpoints, ""
	}
	if exitCodeFor(readError) == exitNotFound {
		return nil, ""
	}
	return nil, readError.Error()
}

// endpointAddresses flattens an Endpoints object's subsets into one entry per
// address, ready addresses first within each subset.
func endpointAddresses(endpoints map[string]interface{}) []endpointAddress {
	rawSubsets, isList := endpoints["subsets"].([]interface{})
	if !isList {
		return nil
	}
	addresses := []endpointAddress{}
	for _, rawSubset := range rawSubsets {
		subset, isMap := rawSubset.(map[string]interface{})
		if !isMap {
			continue
		}
		ports := endpointSubsetPorts(subset)
		for _, readiness := range []struct {
			key     string
			isReady bool
		}{{"addresses", true}, {"notReadyAddresses", false}} {
			rawAddresses, hasAddresses := subset[readiness.key].([]interface{})
			if !hasAddresses {
				continue
			}
			for _, rawAddress := range rawAddresses {
				address, isAddress := rawAddress.(map[string]interface{})
				if !isAddress {
					continue
				}
				target := ""
				if targetName := getNestedString(address, "targetRef", "name"); targetName != "" {
					target = fmt.Sprintf("%s/%s", strings.ToLower(getNestedString(address, "targetRef", "kind")), targetName)
				}
				addresses = append(addresses, endpointAddress{
					ip:      getNestedString(address, "ip"),
					ports:   ports,
					isReady: readiness.isReady,
					target:  target,
				})
			}
		}
	}
	return addresses
}

func endpointSubsetPorts(subset map[string]interface{}) []endpointPort {
	rawPorts, isList := subset["ports"].([]interface{})
	if !isList {
		return nil
	}
	ports := make([]endpointPort, 0, len(rawPorts))
	for _, rawPort := range rawPorts {
		port, isMap := rawPort.(map[string]interface{})
		if !isMap {
			continue
		}
		ports = append(ports, endpointPort{
			name:     getNestedString(port, "name"),
			port:     getNestedString(port, "port"),
			protocol: getNestedString(port, "protocol"),
		})
	}
	return ports
}

// endpointsSummary renders the ENDPOINTS cell the way kubectl does: the ready
// addresses as ip:port, the first few in full and the rest counted, and
// <none> when nothing is ready behind the Service.
func endpointsSummary(endpoints map[string]interface{}) string {
	targets := []string{}
	for _, address := range endpointAddresses(endpoints) {
		if !address.isReady {
			continue
		}
		if len(address.ports) == 0 {
			targets = append(targets, address.ip)
			continue
		}
		for _, port := range address.ports {
			targets = append(targets, address.ip+":"+port.port)
		}
	}
	if len(targets) == 0 {
		return "<none>"
	}
	if len(targets) <= endpointsSummaryLimit {
		return strings.Join(targets, ",")
	}
	return fmt.Sprintf("%s + %d more", strings.Join(targets[:endpointsSummaryLimit], ","), len(targets)-endpointsSummaryLimit)
}

// renderServiceRouting prints where a Service sends traffic: its type,
// addresses and selector, each port with the targetPort it forwards to, and
// the addresses behind it with the port each is reached on. A targetPort that
// no longer matches what the pods listen on, or a selector that matches
// nothing, is read off this section instead of showing only as a timeout.
func renderServiceRouting(out io.Writer, result describeResult) {
	service := result.Object
	if serviceType := getNestedString(service, "spec", "type"); serviceType != "" {
		_, _ = fmt.Fprintf(out, "Type:         %s\n", serviceType)
	}
	if clusterIP := getNestedString(service, "spec", "clusterIP"); clusterIP != "" {
		_, _ = fmt.Fprintf(out, "Cluster IP:   %s\n", clusterIP)
	}
	if externalIP := serviceExternalIP(service); externalIP != "<none>" {
		_, _ = fmt.Fprintf(out, "External IP:  %s\n", externalIP)
	}
	selector := "<none>"
	if specification, hasSpecification := getNestedMap(service, "spec"); hasSpecification {
		if pairs := sortedKeyValuePairs(specification["selector"]); pairs != "" {
			selector = pairs
		}
	}
	_, _ = fmt.Fprintf(out, "Selector:     %s\n", selector)

	renderServicePorts(out, service)
	renderServiceEndpoints(out, result)
}

func renderServicePorts(out io.Writer, service map[string]interface{}) {
	_, _ = fmt.Fprintf(out, "\n%s\n", text.Bold.Sprint("Ports"))
	specification, _ := getNestedMap(service, "spec")
	rawPorts, isList := specification["ports"].([]interface{})
	if !isList || len(rawPorts) == 0 {
		_, _ = fmt.Fprintln(out, "This Service declares no ports.")
		return
	}
	portsTable := table.NewWriter()
	portsTable.SetOutputMirror(out)
	portsTable.SetStyle(table.StyleRounded)
	portsTable.AppendHeader(table.Row{"Name", "Protocol", "Port", "Target Port", "Node Port"})
	for _, rawPort := range rawPorts {
		port, isMap := rawPort.(map[string]interface{})
		if !isMap {
			continue
		}
		portsTable.AppendRow(table.Row{
			getNestedString(port, "name"),
			getNestedString(port, "protocol"),
			getNestedString(port, "port"),
			getNestedString(port, "targetPort"),
			getNestedString(port, "nodePort"),
		})
	}
	portsTable.Render()
}

func renderServiceEndpoints(out io.Writer, result describeResult) {
	_, _ = fmt.Fprintf(out, "\n%s\n", text.Bold.Sprint("Endpoints"))
	if result.EndpointsError != "" {
		_, _ = fmt.Fprintf(out, "Could not be read: %s\n", result.EndpointsError)
		return
	}
	if result.Endpoints == nil {
		_, _ = fmt.Fprintln(out, "The cluster has no Endpoints object for this Service.")
		return
	}
	addresses := endpointAddresses(result.Endpoints)
	if len(addresses) == 0 {
		_, _ = fmt.Fprintln(out, "No addresses are behind this Service.")
		return
	}
	endpointsTable := table.NewWriter()
	endpointsTable.SetOutputMirror(out)
	endpointsTable.SetStyle(table.StyleRounded)
	endpointsTable.AppendHeader(table.Row{"Address", "Ports", "Ready", "Target"})
	readyCount := 0
	for _, address := range addresses {
		ready := text.FgRed.Sprint("false")
		if address.isReady {
			ready = text.FgGreen.Sprint("true")
			readyCount++
		}
		endpointsTable.AppendRow(table.Row{address.ip, formatEndpointPorts(address.ports), ready, address.target})
	}
	endpointsTable.Render()
	if readyCount == 0 {
		_, _ = fmt.Fprintln(out, "No address is ready, so the Service has nowhere to send traffic.")
	}
}

func formatEndpointPorts(ports []endpointPort) string {
	rendered := make([]string, 0, len(ports))
	for _, port := range ports {
		entry := port.port
		if port.protocol != "" {
			entry += "/" + port.protocol
		}
		if port.name != "" {
			entry = port.name + ":" + entry
		}
		rendered = append(rendered, entry)
	}
	return strings.Join(rendered, ", ")
}

// sortedKeyValuePairs renders a string map as a sorted k=v list, and anything
// else as the empty string.
func sortedKeyValuePairs(rawEntries interface{}) string {
	entries, isMap := rawEntries.(map[string]interface{})
	if !isMap || len(entries) == 0 {
		return ""
	}
	pairs := make([]string, 0, len(entries))
	for name, value := range entries {
		pairs = append(pairs, fmt.Sprintf("%s=%v", name, value))
	}
	sort.Strings(pairs)
	return strings.Join(pairs, ", ")
}
