package agentaccess

import (
	"fmt"
	"strings"
)

// CallStatusTool is the built-in tool that tells an agent how one of its calls stands.
const CallStatusTool = ReservedToolPrefix + "call_status"

// Definition is the MCP Tool object of t, published on the devices labelled devices (sorted).
func Definition(t *Tool, devices []string) map[string]any {
	props := map[string]any{}
	var required []string
	deviceProp := map[string]any{"type": "string", "enum": devices, "description": "The device to run on."}
	if len(devices) == 1 {
		deviceProp["default"] = devices[0]
	} else {
		required = append(required, "device")
	}
	props["device"] = deviceProp

	var desc strings.Builder
	if t.Description != "" {
		desc.WriteString(t.Description)
		desc.WriteString("\n\n")
	}
	readOnly := false
	switch t.Kind {
	case KindScript:
		fmt.Fprintf(&desc, "Runs a fixed script on the chosen device and returns its output.")
		if t.Script != nil {
			for _, p := range t.Script.Params {
				props[p.Name] = paramSchema(p)
				if p.Required {
					required = append(required, p.Name)
				}
			}
		}
	case KindHTTP:
		h := t.HTTP
		readOnly = t.ReadOnly()
		methods := []string{"GET"}
		var prefixes []string
		if h != nil {
			methods, prefixes = h.Methods, h.PathPrefixes
		}
		fmt.Fprintf(&desc, "Sends an HTTP request to a service reached through the chosen device and returns the response "+
			"(redirects aren't followed). The path must start with one of: %s.", strings.Join(prefixes, ", "))
		props["method"] = map[string]any{"type": "string", "enum": methods, "default": methods[0]}
		props["path"] = map[string]any{"type": "string", "maxLength": 2048,
			"description": "The path, with an optional query string, starting with one of: " + strings.Join(prefixes, ", ")}
		if !readOnly {
			props["body"] = map[string]any{"type": "string", "maxLength": MaxRequestBody, "description": "The request body, for methods other than GET and HEAD."}
			props["content_type"] = map[string]any{"type": "string", "description": "The body's media type (default application/json)."}
		}
		required = append(required, "path")
	}
	switch {
	case t.Approval == ApprovalAlways:
		desc.WriteString(" Every call needs a person's approval: the first call files a request and answers \"waiting for approval\"; once approved, call again with the same arguments.")
	case t.Approval == ApprovalWrites && !readOnly:
		desc.WriteString(" Requests other than GET and HEAD need a person's approval: the first call files a request and answers \"waiting for approval\"; once approved, call again with the same arguments.")
	}
	desc.WriteString(" Some devices need a person's approval before any use; the answer says so.")
	schema := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		schema["required"] = required
	}
	title := t.Title
	if title == "" {
		title = t.Name
	}
	return map[string]any{
		"name":        t.Name,
		"title":       title,
		"description": desc.String(),
		"inputSchema": schema,
		"annotations": map[string]any{
			"title":           title,
			"readOnlyHint":    readOnly,
			"destructiveHint": !readOnly,
			"idempotentHint":  readOnly,
			"openWorldHint":   false,
		},
	}
}

func paramSchema(p Param) map[string]any {
	s := map[string]any{}
	if p.Description != "" {
		s["description"] = p.Description
	}
	switch p.Type {
	case ParamInteger:
		s["type"] = "integer"
		if p.Min != nil {
			s["minimum"] = *p.Min
		}
		if p.Max != nil {
			s["maximum"] = *p.Max
		}
	case ParamBoolean:
		s["type"] = "boolean"
	case ParamEnum:
		s["type"] = "string"
		s["enum"] = p.Values
	default:
		s["type"] = "string"
		n := p.MaxLength
		if n <= 0 {
			n = DefaultStringLength
		}
		s["maxLength"] = n
		if p.Pattern != "" {
			s["pattern"] = "^(?:" + p.Pattern + ")$"
		}
	}
	return s
}

// StatusToolDefinition is the MCP Tool object of procy_call_status.
func StatusToolDefinition() map[string]any {
	return map[string]any{
		"name":  CallStatusTool,
		"title": "Procy call status",
		"description": "Tells how one of your earlier calls stands: whether a call that waits for a person's approval was " +
			"decided, and the result of a call that ended (kept for a day). Give the call_id from the earlier answer.",
		"inputSchema": map[string]any{"type": "object", "additionalProperties": false, "required": []string{"call_id"},
			"properties": map[string]any{"call_id": map[string]any{"type": "string", "maxLength": 64}}},
		"annotations": map[string]any{"title": "Procy call status", "readOnlyHint": true, "destructiveHint": false,
			"idempotentHint": true, "openWorldHint": false},
	}
}
