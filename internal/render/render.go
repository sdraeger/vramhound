package render

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"vramhound/internal/attrib"
	"vramhound/internal/probe"
)

func IsTTY(file *os.File) bool {
	info, err := file.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

func ClearScreen(w io.Writer) {
	fmt.Fprint(w, "\033[H\033[2J")
}

func WriteJSON(w io.Writer, value any) error {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

func WriteJSONLine(w io.Writer, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, string(data))
	return err
}

func ClaimsTable(claims []attrib.ResourceClaim) string {
	var builder strings.Builder
	tw := tabwriter.NewWriter(&builder, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "NODE\tGPU\tTYPE\tUSED/TOTAL\tUSER\tPID\tVRAM\tSTATUS\tCOMMAND/SESSION")
	for _, claim := range claims {
		session := claim.ProcessCommand
		if claim.SessionType != "" {
			session = fmt.Sprintf("%s/%s", claim.ProcessCommand, claim.SessionType)
			if claim.SessionName != "" {
				session += ":" + claim.SessionName
			}
		}
		fmt.Fprintf(tw, "%s\t%d\t%s\t%s\t%s\t%d\t%s\t%s\t%s\n",
			claim.Node,
			claim.GPUIndex,
			processType(claim.GPUProcessType),
			usedTotal(claim.UsedVRAMMiB, claim.GPUTotalMiB),
			claim.User,
			claim.PID,
			formatGiB(claim.UsedVRAMMiB),
			claim.Status,
			session,
		)
	}
	tw.Flush()
	if len(claims) == 0 {
		builder.WriteString("No GPU processes found.\n")
	}
	return builder.String()
}

func Warnings(warnings []probe.Warning) string {
	if len(warnings) == 0 {
		return ""
	}
	var builder strings.Builder
	builder.WriteString("\nWarnings:\n")
	for _, warning := range warnings {
		if warning.Node != "" || warning.Probe != "" {
			fmt.Fprintf(&builder, "- %s/%s: %s\n", warning.Node, warning.Probe, warning.Message)
		} else {
			fmt.Fprintf(&builder, "- %s\n", warning.Message)
		}
	}
	return builder.String()
}

func Explain(snapshot probe.Snapshot, claim attrib.ResourceClaim) string {
	var builder strings.Builder
	fmt.Fprintf(&builder, "Resource claim\n")
	fmt.Fprintf(&builder, "  node: %s\n", claim.Node)
	fmt.Fprintf(&builder, "  gpu: %d %s (%s)\n", claim.GPUIndex, claim.GPUName, claim.GPUUUID)
	if claim.GPUProcessType != "" {
		fmt.Fprintf(&builder, "  gpu process type: %s\n", claim.GPUProcessType)
	}
	fmt.Fprintf(&builder, "  pid: %d\n", claim.PID)
	fmt.Fprintf(&builder, "  user: %s\n", claim.User)
	fmt.Fprintf(&builder, "  vram: %s\n", formatGiB(claim.UsedVRAMMiB))
	fmt.Fprintf(&builder, "  age: %s\n", claim.ProcessAge.Round(time.Second))
	fmt.Fprintf(&builder, "  cpu: %.1f%%\n", claim.CPUPercent)
	fmt.Fprintf(&builder, "\nAttribution\n")
	if claim.SessionType == "" {
		fmt.Fprintf(&builder, "  session: unknown\n")
	} else {
		fmt.Fprintf(&builder, "  session: %s %s\n", claim.SessionType, claim.SessionName)
	}
	fmt.Fprintf(&builder, "  command: %s\n", claim.ProcessCommand)
	fmt.Fprintf(&builder, "\nStatus\n")
	fmt.Fprintf(&builder, "  status: %s\n", claim.Status)
	fmt.Fprintf(&builder, "  confidence: %.2f\n", claim.StatusConfidence)
	fmt.Fprintf(&builder, "\nReasons\n")
	for _, reason := range claim.Reasons {
		fmt.Fprintf(&builder, "  - %s\n", reason)
	}
	unavailable := unavailable(snapshot, claim.Node)
	if len(unavailable) > 0 {
		fmt.Fprintf(&builder, "\nUnavailable data\n")
		for _, item := range unavailable {
			fmt.Fprintf(&builder, "  - %s\n", item)
		}
	}
	return builder.String()
}

func unavailable(snapshot probe.Snapshot, nodeName string) []string {
	var values []string
	for _, node := range snapshot.Nodes {
		if node.Name != nodeName {
			continue
		}
		for name, capability := range node.Capabilities {
			if !capability.Available {
				if capability.Message != "" {
					values = append(values, fmt.Sprintf("%s: %s", name, capability.Message))
				} else {
					values = append(values, name)
				}
			}
		}
	}
	return values
}

func usedTotal(used, total int) string {
	if total <= 0 {
		return fmt.Sprintf("%s/?", formatGiB(used))
	}
	return fmt.Sprintf("%s/%s", formatGiB(used), formatGiB(total))
}

func processType(value string) string {
	if value == "" {
		return "-"
	}
	return value
}

func formatGiB(mib int) string {
	return fmt.Sprintf("%.1f GiB", float64(mib)/1024.0)
}
