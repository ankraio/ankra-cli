package cmd

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"ankra/internal/client"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/jedib0t/go-pretty/v6/text"
	"golang.org/x/term"
)

func stackListWidth() int {
	if width, _, err := term.GetSize(int(os.Stdout.Fd())); err == nil && width > 0 {
		return width
	}
	if width, err := strconv.Atoi(os.Getenv("COLUMNS")); err == nil && width > 0 {
		return width
	}
	return 120
}

// Wrap each line independently. WrapSoft alone can join a stack's name
// to the start of its description when a line is too long.
func wrapStackCell(cell string, width int) string {
	lines := strings.Split(cell, "\n")
	for i, line := range lines {
		lines[i] = text.WrapSoft(line, width)
	}
	return strings.Join(lines, "\n")
}

func printStackTable(stacks []client.ClusterStackListItem, pageStates map[int]string) {
	width := stackListWidth()
	t := table.NewWriter()
	t.SetOutputMirror(os.Stdout)
	t.SetStyle(table.StyleRounded)
	t.Style().Options.SeparateRows = true
	// Keep the deploy and attention columns together even at 80 columns.
	// In the compact layout counts share one cell and wave follows state.
	compact := width < 120
	if compact {
		t.AppendHeader(table.Row{"Name / Desc.", "State", "Parts", "Last deploy", "Attention"})
		t.SetColumnConfigs([]table.ColumnConfig{
			{Number: 1, WidthMax: max(8, width-65), WidthMaxEnforcer: wrapStackCell},
			{Number: 2, WidthMax: 13, WidthMaxEnforcer: wrapStackCell},
			{Number: 3, WidthMax: 12, WidthMaxEnforcer: wrapStackCell},
			{Number: 4, WidthMax: 12, WidthMaxEnforcer: wrapStackCell},
			{Number: 5, WidthMax: 12, WidthMaxEnforcer: wrapStackCell},
		})
	} else {
		// Reserve 22 cells for "○ uninstalled (failed)". Shorten the
		// application count heading before squeezing names below 17.
		applications, fixedWidth := "Applications", 111
		if width < 128 {
			applications, fixedWidth = "Apps", 103
		}
		t.AppendHeader(table.Row{"Name / Desc.", "State", "Wave", "Manifests", "Addons", applications, "Last deploy", "Attention"})
		t.SetColumnConfigs([]table.ColumnConfig{
			{Number: 1, WidthMax: width - fixedWidth, WidthMaxEnforcer: wrapStackCell},
			{Number: 2, WidthMax: 22, WidthMaxEnforcer: wrapStackCell},
			{Number: 3, WidthMax: 5, WidthMaxEnforcer: wrapStackCell},
			{Number: 7, WidthMax: 20, WidthMaxEnforcer: wrapStackCell},
			{Number: 8, WidthMax: 12, WidthMaxEnforcer: wrapStackCell},
		})
	}
	for i := range stacks {
		stack := &stacks[i]
		status := readStackStatus(stack, pageStates[stack.ResponsePage])
		name := stack.Name
		if stack.Description != "" {
			name += "\n· " + stack.Description
		}
		state := stackListState(stack, status)
		deploy := strings.Replace(status.deploy, " · ", "\n", 1)
		attention := strings.Replace(status.attention, " · ", "\n", 1)
		wave := formatDeployWave(stack.DeployWave)
		if compact {
			if status.draft {
				wave = "Draft wave " + wave
			} else {
				wave = "Wave " + wave
			}
			parts := fmt.Sprintf("Manifests: %d\nAddons: %d\nApps: %d", len(stack.Manifests), len(stack.Addons), len(stack.Applications))
			t.AppendRow(table.Row{name, state + "\n" + wave, parts, deploy, attention})
		} else {
			if status.draft {
				wave = "Draft\n" + wave
			}
			t.AppendRow(table.Row{name, state, wave, len(stack.Manifests), len(stack.Addons), len(stack.Applications), deploy, attention})
		}
	}
	t.Render()
}

// An uninstalled stack's own state can still read up. Keep any other
// state it reports beside the mark.
func stackListState(stack *client.ClusterStackListItem, status stackStatus) string {
	if status.draft {
		return status.state
	}
	state := stack.State
	switch {
	case stack.Uninstalled:
		mark := "○ uninstalled"
		if status.partlyUninstalled {
			mark = "Partly uninstalled"
		}
		if state != "" && !strings.EqualFold(state, "up") {
			mark += " (" + state + ")"
		}
		return text.FgYellow.Sprint(mark)
	case strings.EqualFold(state, "up"), state == "":
		return status.state
	case strings.EqualFold(state, "failed"):
		return text.FgRed.Sprint("✗ " + state)
	default:
		return text.FgYellow.Sprint("⟳ " + state)
	}
}
