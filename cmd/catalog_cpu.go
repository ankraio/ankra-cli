package cmd

import "fmt"

// documentedCPUVendor renders the CPU maker a provider documents for an
// instance type, "-" when it documents none. The platform answers null for
// anything the provider does not document, which is unknown, not "none".
func documentedCPUVendor(vendor *string) string {
	if vendor == nil || *vendor == "" {
		return "-"
	}
	return *vendor
}

// documentedCPUName renders the CPU a provider documents for an instance
// type: its model when it names one, otherwise its maker, "-" for neither.
func documentedCPUName(vendor, model *string) string {
	if model != nil && *model != "" {
		return *model
	}
	return documentedCPUVendor(vendor)
}

// x86LevelLabel renders an x86-64 microarchitecture level as "v3", "-" when
// the provider documents no CPU generation to derive it from. v3 and up
// have AVX2: an image built for x86-64-v3 exits 132 on a lower level.
func x86LevelLabel(level *int) string {
	if level == nil {
		return "-"
	}
	return fmt.Sprintf("v%d", *level)
}

// documentedCPUSummary renders what a provider documents about a type's CPU
// on one line: model (or vendor), x86-64 level and shared or dedicated
// vCPUs, "CPU not documented" when it documents nothing.
func documentedCPUSummary(vendor, model *string, level *int, cpuType *string) string {
	summary := ""
	switch {
	case model != nil && *model != "":
		summary = *model
	case vendor != nil && *vendor != "":
		summary = *vendor
	}
	if level != nil {
		summary = joinCPUParts(summary, fmt.Sprintf("x86-64-v%d", *level))
	}
	if cpuType != nil && *cpuType != "" {
		summary = joinCPUParts(summary, *cpuType+" vCPU")
	}
	if summary == "" {
		return "CPU not documented"
	}
	return summary
}

// joinCPUParts joins two parts of a CPU summary with a comma.
func joinCPUParts(left, right string) string {
	if left == "" {
		return right
	}
	return left + ", " + right
}

// formatOptionalPrice renders an optional monthly price with two
// decimals, "-" when the platform has none: an unknown price is not free.
func formatOptionalPrice(price *float64) string {
	if price == nil {
		return "-"
	}
	return fmt.Sprintf("%.2f", *price)
}
