package cmd

// providerGroupLong is the help of an `ankra cluster <provider>` group: what
// the group itself does (intro), then the provider-agnostic `ankra cluster`
// verbs that do the day-2 work on its clusters. Without the second half a
// group's help read as if the provider could only be created, stopped and
// inspected, because the verbs that add node groups, scale, upgrade or reach
// the nodes live one level up and detect the provider themselves.
// standaloneVMs adds the VM verbs for the providers that have them
// (standaloneVMKinds).
func providerGroupLong(intro string, standaloneVMs bool) string {
	verbs := `

Day-2 work on an existing cluster uses the 'ankra cluster' verbs, which detect
the provider from the cluster:
  ankra cluster node-group ...           add, scale, resize, label, taint and autoscale node groups,
                                         and abandon a pending resize (abandon-resize)
  ankra cluster scale <cluster> <n>      scale the default worker pool
  ankra cluster upgrade <cluster> <v>    upgrade Kubernetes
  ankra cluster ssh-keys ...             the SSH keys authorised on the nodes
  ankra cluster access-info <cluster>    the bastion address and ready-to-run SSH commands`
	if standaloneVMs {
		verbs += `
  ankra cluster vms ...                  standalone VMs on the cluster's network`
	}
	return intro + verbs + `
  ankra cluster deprovision <cluster>    tear the cluster down`
}
