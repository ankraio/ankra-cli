package deployfile

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// Reach is how far one object of a manifest applies.
type Reach int

const (
	// ReachNamespace is a kind that lives in one namespace.
	ReachNamespace Reach = iota
	// ReachCluster is a kind that applies to the whole cluster.
	ReachCluster
	// ReachUnknown is a kind Kubernetes does not have itself. The definition
	// that adds it to the cluster says how far it reaches.
	ReachUnknown
)

const (
	permissionsGroup    = "rbac.authorization.k8s.io"
	renderedByteLimit   = 4 * TotalByteLimit
	variablePasses      = 3
	stackNameVariable   = "stack_name"
	placeholderTemplate = "ankra0reference0%s0ankra"
)

var (
	// anyReferencePattern is the reference the platform fills in: any letters,
	// digits and underscores, not only an input's capital ones.
	anyReferencePattern = regexp.MustCompile(`\$\{\{\s*ankra\.(\w+)\s*\}\}`)
	placeholderPattern  = regexp.MustCompile(`ankra0reference0(\w+?)0ankra`)

	// platformVariables are the ones the platform has a value for itself.
	platformVariables = []string{"cluster_domain", "cluster_issuer", "ingress_class", stackNameVariable, "storage_class"}

	kubernetesGroups = []string{"", "admissionregistration.k8s.io", "apiextensions.k8s.io", "apiregistration.k8s.io", "apps", "authentication.k8s.io",
		"authorization.k8s.io", "autoscaling", "batch", "certificates.k8s.io", "coordination.k8s.io", "discovery.k8s.io", "events.k8s.io", "extensions",
		"flowcontrol.apiserver.k8s.io", "networking.k8s.io", "node.k8s.io", "policy", permissionsGroup, "resource.k8s.io", "scheduling.k8s.io", "storage.k8s.io"}

	clusterKinds = []string{"APIService", "CSIDriver", "CSINode", "CertificateSigningRequest", "ClusterRole", "ClusterRoleBinding", "ClusterTrustBundle",
		"ComponentStatus", "CustomResourceDefinition", "DeviceClass", "DeviceTaintRule", "FlowSchema", "IPAddress", "IngressClass", "MutatingAdmissionPolicy",
		"MutatingAdmissionPolicyBinding", "MutatingWebhookConfiguration", "Namespace", "Node", "PersistentVolume", "PodSecurityPolicy", "PriorityClass",
		"PriorityLevelConfiguration", "ResourceSlice", "RuntimeClass", "ServiceCIDR", "StorageClass", "ValidatingAdmissionPolicy",
		"ValidatingAdmissionPolicyBinding", "ValidatingWebhookConfiguration", "VolumeAttachment", "VolumeAttributesClass"}

	namespaceKinds = []string{"CSIStorageCapacity", "ConfigMap", "ControllerRevision", "CronJob", "DaemonSet", "Deployment", "EndpointSlice", "Endpoints",
		"Event", "HorizontalPodAutoscaler", "Ingress", "Job", "Lease", "LimitRange", "NetworkPolicy", "PersistentVolumeClaim", "Pod", "PodDisruptionBudget",
		"PodTemplate", "ReplicaSet", "ReplicationController", "ResourceClaim", "ResourceClaimTemplate", "ResourceQuota", "Role", "RoleBinding", "Secret",
		"Service", "ServiceAccount", "StatefulSet"}
)

// Object is one Kubernetes object a manifest creates.
type Object struct {
	Kind      string
	Name      string
	Namespace string
	Images    []string
	Reach     Reach
	// GivesRole is the role a binding gives, such as "ClusterRole admin".
	GivesRole string
	// IsPermission is set for the kinds that say who may do what.
	IsPermission bool
}

// ManifestReview is what one manifest creates.
type ManifestReview struct {
	Name    string
	Objects []Object
}

// UndeclaredError names the variables a deploy file refers to and does not
// declare.
type UndeclaredError struct {
	Names []string
}

func (undeclared *UndeclaredError) Error() string {
	return fmt.Sprintf("it uses variables it does not declare: %s. The repository's author has to declare each one in %s, under spec.inputs or spec.stack.variables",
		strings.Join(undeclared.Names, ", "), Path)
}

// Review reads every manifest as the platform will apply it: with the stack's
// variables filled in, since a value can add an object of its own. A manifest
// that is not Kubernetes YAML then is refused, and so is a file that uses a
// variable it does not declare and that is not one of the platform's own.
func (file *File) Review(stackName string, variables map[string]string) ([]ManifestReview, error) {
	declared := map[string]string{stackNameVariable: stackName}
	for name, value := range variables {
		declared[name] = value
	}
	undeclared := []string{}
	note := func(name string) {
		if !slices.Contains(undeclared, name) {
			undeclared = append(undeclared, name)
		}
	}
	refuse := func(text string) {
		for _, match := range anyReferencePattern.FindAllStringSubmatch(text, -1) {
			if _, isDeclared := declared[match[1]]; !isDeclared && !slices.Contains(platformVariables, match[1]) {
				note(match[1])
			}
		}
		for _, standIn := range []string{"", placeholderOf("value")} {
			for _, match := range anyReferencePattern.FindAllStringSubmatch(anyReferencePattern.ReplaceAllString(text, standIn), -1) {
				note(match[1])
			}
		}
	}
	if expandError := expandVariables(declared); expandError != nil {
		return nil, expandError
	}
	for _, value := range declared {
		refuse(value)
	}
	secrets, emptySecrets := map[string]string{}, map[string]string{}
	for _, input := range file.Spec.Inputs {
		if input.Secret {
			secrets[input.Name], emptySecrets[input.Name] = placeholderOf(input.Name), ""
		}
	}
	texts := []string{}
	for _, manifest := range file.Spec.Stack.Manifests {
		text, fillError := fillVariables(WithSecretReferences(manifest.Text, secrets), declared)
		if fillError != nil {
			return nil, fmt.Errorf("the manifest %s: %w", manifest.Name, fillError)
		}
		withoutSecrets, fillError := fillVariables(WithSecretReferences(manifest.Text, emptySecrets), declared)
		if fillError != nil {
			return nil, fmt.Errorf("the manifest %s: %w", manifest.Name, fillError)
		}
		refuse(text)
		refuse(withoutSecrets)
		texts = append(texts, text)
	}
	if len(undeclared) > 0 {
		slices.Sort(undeclared)
		return nil, &UndeclaredError{Names: undeclared}
	}
	reviews := []ManifestReview{}
	for index, manifest := range file.Spec.Stack.Manifests {
		for _, match := range anyReferencePattern.FindAllStringSubmatch(texts[index], -1) {
			if _, isDeclared := declared[match[1]]; isDeclared {
				return nil, fmt.Errorf("the manifest %s: the variable %s refers to other variables too many times over", manifest.Name, match[1])
			}
		}
		text := anyReferencePattern.ReplaceAllString(texts[index], placeholderOf("${1}"))
		objects, objectsError := objectsOf(text)
		if objectsError != nil {
			return nil, fmt.Errorf("the manifest %s cannot be read, so what it creates is not known: %w", manifest.Name, objectsError)
		}
		reviews = append(reviews, ManifestReview{Name: manifest.Name, Objects: objects})
	}
	return reviews, nil
}

func placeholderOf(name string) string {
	return fmt.Sprintf(placeholderTemplate, name)
}

// expandVariables fills in the variables that variables refer to, as many
// times over as the platform does.
func expandVariables(variables map[string]string) error {
	for range variablePasses {
		for name, value := range variables {
			filled, fillError := fillVariables(value, variables)
			if fillError != nil {
				return fmt.Errorf("the variable %s: %w", name, fillError)
			}
			variables[name] = filled
		}
	}
	return nil
}

func fillVariables(text string, variables map[string]string) (string, error) {
	var filled strings.Builder
	position := 0
	for _, match := range anyReferencePattern.FindAllStringSubmatchIndex(text, -1) {
		value, isDeclared := variables[text[match[2]:match[3]]]
		if !isDeclared {
			value = text[match[0]:match[1]]
		}
		filled.WriteString(text[position:match[0]])
		filled.WriteString(value)
		position = match[1]
		if filled.Len() > renderedByteLimit {
			return "", errors.New("it is too large once its variables are filled in")
		}
	}
	filled.WriteString(text[position:])
	return filled.String(), nil
}

func objectsOf(text string) ([]Object, error) {
	decoder := yaml.NewDecoder(strings.NewReader(text))
	objects := []Object{}
	for {
		var document any
		decodeError := decoder.Decode(&document)
		if errors.Is(decodeError, io.EOF) {
			break
		}
		if decodeError != nil {
			return nil, fmt.Errorf("it is not valid YAML: %w", decodeError)
		}
		if document == nil {
			continue
		}
		if names := referencesIn(nil, document); len(names) > 0 {
			return nil, fmt.Errorf("it writes the variable %s with YAML escapes", names[0])
		}
		found, objectError := objectsIn(document)
		if objectError != nil {
			return nil, objectError
		}
		objects = append(objects, found...)
	}
	if len(objects) == 0 {
		return nil, errors.New("it holds no Kubernetes object")
	}
	return objects, nil
}

// referencesIn collects the references in the document's own text. They were
// all replaced before it was parsed, so one that is left was written with
// escapes.
func referencesIn(names []string, value any) []string {
	switch node := value.(type) {
	case string:
		for _, match := range anyReferencePattern.FindAllStringSubmatch(node, -1) {
			names = append(names, match[1])
		}
	case []any:
		for _, entry := range node {
			names = referencesIn(names, entry)
		}
	case map[string]any:
		for name, entry := range node {
			names = referencesIn(referencesIn(names, name), entry)
		}
	case map[any]any:
		for name, entry := range node {
			names = referencesIn(referencesIn(names, name), entry)
		}
	}
	return names
}

func objectsIn(document any) ([]Object, error) {
	fields, isMapping := document.(map[string]any)
	if !isMapping {
		return nil, errors.New("it holds something that is not a Kubernetes object")
	}
	version, kind := textField(fields, "apiVersion"), textField(fields, "kind")
	if version == "" || kind == "" {
		return nil, errors.New("it holds an object without an apiVersion or a kind")
	}
	if items, hasItems := fields["items"].([]any); hasItems && strings.HasSuffix(kind, "List") {
		objects := []Object{}
		for _, item := range items {
			found, itemError := objectsIn(item)
			if itemError != nil {
				return nil, itemError
			}
			objects = append(objects, found...)
		}
		return objects, nil
	}
	metadata, _ := fields["metadata"].(map[string]any)
	name := textField(metadata, "name")
	if prefix := textField(metadata, "generateName"); name == "" && prefix != "" {
		name = prefix + "*"
	}
	if name == "" {
		return nil, fmt.Errorf("it holds a %s without a name", withReferences(kind))
	}
	group, _, isGrouped := strings.Cut(version, "/")
	if !isGrouped {
		group = ""
	}
	object := Object{Kind: withReferences(kind), Name: withReferences(name), Namespace: withReferences(textField(metadata, "namespace")),
		Reach: reachOf(group, kind), IsPermission: group == permissionsGroup}
	if role, isBinding := fields["roleRef"].(map[string]any); isBinding && object.IsPermission {
		object.GivesRole = withReferences(textField(role, "kind") + " " + textField(role, "name"))
	}
	if kind != "ConfigMap" && kind != "Secret" {
		object.Images = appendImages(nil, fields)
	}
	return []Object{object}, nil
}

func reachOf(group string, kind string) Reach {
	isKubernetes := slices.Contains(kubernetesGroups, group)
	switch {
	case isKubernetes && slices.Contains(clusterKinds, kind), !isKubernetes && kind != "Cluster" && strings.HasPrefix(kind, "Cluster"):
		return ReachCluster
	case isKubernetes && slices.Contains(namespaceKinds, kind):
		return ReachNamespace
	default:
		return ReachUnknown
	}
}

// appendImages collects every image the value names, wherever it stands: a
// pod's containers, a pod template of any depth, or a custom kind's own field.
func appendImages(images []string, value any) []string {
	switch node := value.(type) {
	case []any:
		for _, entry := range node {
			images = appendImages(images, entry)
		}
	case map[string]any:
		names := make([]string, 0, len(node))
		for name := range node {
			names = append(names, name)
		}
		slices.Sort(names)
		for _, name := range names {
			image, isText := node[name].(string)
			if volume, isVolume := node[name].(map[string]any); isVolume && name == "image" {
				image, isText = volume["reference"].(string)
			}
			if !isText || (name != "image" && name != "imageName") {
				images = appendImages(images, node[name])
				continue
			}
			if image = withReferences(image); image != "" && !slices.Contains(images, image) {
				images = append(images, image)
			}
		}
	}
	return images
}

func textField(fields map[string]any, name string) string {
	switch value := fields[name].(type) {
	case nil:
		return ""
	case string:
		return value
	default:
		return fmt.Sprint(value)
	}
}

// withReferences shows a variable the platform fills in as the file wrote it.
func withReferences(text string) string {
	return placeholderPattern.ReplaceAllString(text, "$${{ ankra.$1 }}")
}
