package scheduler

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

// ToolCaller is the existing read-only Kubernetes MCP gateway.
type ToolCaller interface {
	Call(context.Context, string, map[string]any) (map[string]any, error)
}

// ClusterReport reads live cluster state using fixed, read-only MCP calls.
func ClusterReport(tools ToolCaller) Collect {
	return func(ctx context.Context) (string, error) {
		if tools == nil {
			return "", fmt.Errorf("Kubernetes MCP unavailable")
		}
		var b strings.Builder
		now := time.Now().UTC()
		fmt.Fprintf(&b, "Cluster report at %s\n", now.Format(time.RFC3339))
		b.WriteString("Scope is limited by Kubernetes MCP permissions.\n")
		type source struct {
			label, tool string
			args        map[string]any
		}
		sources := []source{
			{"Nodes", "k8s_resources_list", map[string]any{"apiVersion": "v1", "kind": "Node"}},
			{"Pods", "k8s_resources_list", map[string]any{"apiVersion": "v1", "kind": "Pod"}},
			{"Deployments", "k8s_resources_list", map[string]any{"apiVersion": "apps/v1", "kind": "Deployment"}},
			{"Warning events (last hour)", "k8s_events_list", map[string]any{"fieldSelector": "type=Warning"}},
			{"Infrastructure pods (kube-system)", "k8s_resources_list", map[string]any{"apiVersion": "v1", "kind": "Pod", "namespace": "kube-system"}},
		}
		available := 0
		for i, src := range sources {
			rows, truncated, err := listRows(ctx, tools, src.tool, src.args)
			fmt.Fprintf(&b, "\n%s\n", src.label)
			if err != nil {
				b.WriteString("Unavailable (Kubernetes MCP request or response failed).\n")
				continue
			}
			available++
			lines := []string{}
			healthy, unhealthy, unknown := 0, 0, 0
			for _, row := range rows {
				row = resourceRow(row)
				name := field(row, "Name")
				ns := field(row, "Namespace")
				if ns == "" && i == 4 {
					ns = "kube-system"
				}
				if ns != "" {
					name = ns + "/" + name
				}
				switch i {
				case 0:
					status := field(row, "Status")
					if status == "" {
						unknown++
					} else if strings.Split(status, ",")[0] == "Ready" {
						healthy++
					} else {
						unhealthy++
						lines = append(lines, name+" "+status)
					}
				case 1, 4:
					status, ready := field(row, "Status"), field(row, "Ready")
					if status == "" || (status == "Running" && ready == "") {
						unknown++
						continue
					}
					good := (status == "Succeeded" || status == "Completed" || (status == "Running" && allReady(ready)))
					if good {
						healthy++
					} else {
						unhealthy++
						lines = append(lines, name+" "+status+" ready="+ready)
					}
					if i == 4 {
						lines = append(lines, "Infrastructure pod "+name+" "+status+" ready="+ready)
					}
				case 2:
					ready := field(row, "Ready")
					if ready == "" {
						unknown++
					} else if allReady(ready) || ready == "0/0" {
						healthy++
					} else {
						unhealthy++
						lines = append(lines, name+" ready="+ready)
					}
				case 3:
					if typ := field(row, "Type"); typ != "" && typ != "Warning" {
						continue
					}
					stamp := field(row, "Timestamp")
					ts, ok := eventTime(stamp)
					if !ok {
						unknown++
						lines = append(lines, "Time unknown: "+field(row, "InvolvedObject")+" "+field(row, "Reason"))
						continue
					}
					if ts.Before(now.Add(-time.Hour)) {
						continue
					}
					unhealthy++
					lines = append(lines, stamp+" "+ns+" "+field(row, "InvolvedObject")+" "+field(row, "Reason"))
				}
			}
			if i == 3 {
				fmt.Fprintf(&b, "Recent warnings=%d, unknown timestamps=%d\n", unhealthy, unknown)
			} else {
				fmt.Fprintf(&b, "Healthy=%d, unhealthy=%d, unknown=%d\n", healthy, unhealthy, unknown)
			}
			sort.Strings(lines)
			if len(lines) > 100 {
				lines = append(lines[:100], "Additional entries omitted.")
			}
			for _, line := range lines {
				fmt.Fprintf(&b, "- %s\n", line)
			}
			if truncated {
				b.WriteString("Results truncated at page limit.\n")
			}
		}
		if available == 0 {
			return "", fmt.Errorf("all Kubernetes MCP queries failed")
		}
		return b.String(), nil
	}
}

func listRows(ctx context.Context, tools ToolCaller, name string, args map[string]any) ([]map[string]any, bool, error) {
	var rows []map[string]any
	token := ""
	for page := 0; page < 5; page++ {
		a := map[string]any{"limit": 200}
		for k, v := range args {
			a[k] = v
		}
		if token != "" {
			a["continue"] = token
		}
		out, err := tools.Call(ctx, name, a)
		if err != nil || out == nil || out["error"] != nil {
			return nil, false, fmt.Errorf("MCP request failed")
		}
		raw, ok := out["result"]
		if !ok {
			raw, ok = out["items"]
		}
		if !ok {
			return nil, false, fmt.Errorf("missing structured list")
		}
		switch list := raw.(type) {
		case []any:
			for _, item := range list {
				row, ok := item.(map[string]any)
				if !ok {
					return nil, false, fmt.Errorf("invalid row")
				}
				rows = append(rows, row)
			}
		case []map[string]any:
			rows = append(rows, list...)
		default:
			return nil, false, fmt.Errorf("invalid structured list")
		}
		next, _ := out["continue"].(string)
		if next == "" {
			return rows, false, nil
		}
		if next == token {
			return rows, true, nil
		}
		token = next
	}
	return rows, true, nil
}

func field(row map[string]any, key string) string {
	for k, v := range row {
		if strings.EqualFold(k, key) {
			s := strings.Join(strings.Fields(fmt.Sprint(v)), " ")
			if v == nil {
				return ""
			}
			r := []rune(s)
			if len(r) > 120 {
				s = string(r[:120]) + "…"
			}
			return s
		}
	}
	return ""
}
func allReady(s string) bool {
	var n, d int
	if _, err := fmt.Sscanf(s, "%d/%d", &n, &d); err != nil {
		return false
	}
	return n == d && d > 0
}
func eventTime(s string) (time.Time, bool) {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999 -0700 MST"} {
		if t, err := time.Parse(layout, s); err == nil && !t.IsZero() {
			return t, true
		}
	}
	return time.Time{}, false
}

// resourceRow also supports the MCP server's YAML list output. Only health
// fields are copied into the report.
func resourceRow(row map[string]any) map[string]any {
	kind, _ := row["kind"].(string)
	if kind == "" || row["metadata"] == nil {
		return row
	}
	meta, _ := row["metadata"].(map[string]any)
	status, _ := row["status"].(map[string]any)
	out := map[string]any{"Name": meta["name"], "Namespace": meta["namespace"]}
	switch kind {
	case "Node":
		if conditions, ok := status["conditions"].([]any); ok {
			for _, v := range conditions {
				c, _ := v.(map[string]any)
				if c["type"] == "Ready" {
					if c["status"] == "True" {
						out["Status"] = "Ready"
					} else {
						out["Status"] = "NotReady"
					}
				}
			}
		}
	case "Pod":
		phase, _ := status["phase"].(string)
		out["Status"] = phase
		if containers, ok := status["containerStatuses"].([]any); ok {
			ready := 0
			for _, v := range containers {
				c, _ := v.(map[string]any)
				if c["ready"] == true {
					ready++
				}
				state, _ := c["state"].(map[string]any)
				waiting, _ := state["waiting"].(map[string]any)
				if reason, ok := waiting["reason"].(string); ok && reason != "" {
					out["Status"] = reason
				}
			}
			out["Ready"] = fmt.Sprintf("%d/%d", ready, len(containers))
		}
	case "Deployment":
		spec, _ := row["spec"].(map[string]any)
		desired, ok := spec["replicas"]
		if !ok {
			desired = 1
		}
		ready, ok := status["readyReplicas"]
		if !ok {
			ready = 0
		}
		out["Ready"] = fmt.Sprintf("%v/%v", ready, desired)
	}
	return out
}
