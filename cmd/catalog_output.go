package cmd

// Structured output for the provider catalog lists (`ankra cluster hetzner
// locations`, `digitalocean sizes`, `proxmox storages` and their siblings,
// ankra-ujbj6s.10). Agents and scripts read these with -o json|yaml instead of
// scraping the tables, so an empty catalog prints as an empty list, never as
// null, and a filter such as --available-only applies to the structured
// output exactly as it does to the table.

// catalogItems is the list -o json|yaml prints: items, or an empty list when
// the platform answered none.
func catalogItems[T any](items []T) []T {
	if items == nil {
		return []T{}
	}
	return items
}

// availableCatalogItems keeps only the items isAvailable accepts when
// availableOnly is set, and every item otherwise. The result is never nil.
func availableCatalogItems[T any](items []T, availableOnly bool, isAvailable func(T) bool) []T {
	if !availableOnly {
		return catalogItems(items)
	}
	kept := make([]T, 0, len(items))
	for _, item := range items {
		if isAvailable(item) {
			kept = append(kept, item)
		}
	}
	return kept
}
