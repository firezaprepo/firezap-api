package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"

	"github.com/firezaprepo/firezap-api/internal/auth"
	"github.com/firezaprepo/firezap-api/internal/store"
)

// MCP (Model Context Protocol) server at POST /mcp, over the Streamable HTTP transport with
// plain JSON answers. It lets an AI agent use the API as a set of tools.
//
// Authentication is the same Bearer key as the REST API. With an instance key every tool acts
// on that instance; with the admin key the tools take an "instance" argument and list_instances
// is available. Each tool runs the matching REST route in-process, with the caller's key, so
// the same validation, sending limits and errors apply: MCP adds no way around them.

const mcpLatestVersion = "2025-06-18"

// mcpVersions are the protocol versions this server speaks, newest first.
var mcpVersions = []string{mcpLatestVersion, "2025-03-26", "2024-11-05"}

// mcpTool is a tool and the REST route behind it. Its arguments (minus "instance") become the
// JSON body, or fill {placeholders} in the path for GET routes.
type mcpTool struct {
	Name        string
	Description string
	Method      string
	Path        string // relative to /instances/{id} unless AdminOnly
	AdminOnly   bool
	Props       map[string]any
	Required    []string
}

func str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

var mcpTools = []mcpTool{
	{Name: "list_instances", Description: "List every instance (WhatsApp number) on this server with its status. Needs the admin key.",
		Method: "GET", Path: "/instances", AdminOnly: true},
	{Name: "get_instance", Description: "Status of the instance: connected or not, the linked number, profile name and webhook counts.",
		Method: "GET", Path: ""},
	{Name: "send_text", Description: "Send a text message to a phone number (country code + area code + number, digits only) or a group JID.",
		Method: "POST", Path: "/messages/text",
		Props:    map[string]any{"to": str("Phone number such as 5511900000001, or a group JID ending in @g.us"), "text": str("Message text (up to 4096 characters)")},
		Required: []string{"to", "text"}},
	{Name: "send_media", Description: "Send an image, video, audio or document from a public URL.",
		Method: "POST", Path: "/messages/media",
		Props: map[string]any{
			"to":       str("Phone number or group JID"),
			"type":     map[string]any{"type": "string", "enum": []string{"image", "video", "audio", "document"}},
			"url":      str("Public https URL of the file"),
			"caption":  str("Optional caption (image, video, document)"),
			"fileName": str("Optional file name shown for documents"),
		},
		Required: []string{"to", "type", "url"}},
	{Name: "send_template", Description: "Send an approved message template (Cloud API instances only). Templates are the only messages delivered to a contact who has not written in the last 24 hours.",
		Method: "POST", Path: "/messages/template",
		Props: map[string]any{
			"to":         str("Phone number such as 5511900000001"),
			"name":       str("Template name, as approved in WhatsApp Manager"),
			"language":   str("Template language code, such as pt_BR or en_US"),
			"components": map[string]any{"type": "array", "items": map[string]any{"type": "object"}, "description": "Optional: the template's variables, header media and buttons, in the Cloud API format"},
		},
		Required: []string{"to", "name", "language"}},
	{Name: "send_buttons", Description: "Send a text with up to 3 reply buttons (Cloud API instances only). The choice comes back as a button_reply message with the button id.",
		Method: "POST", Path: "/messages/buttons",
		Props: map[string]any{
			"to": str("Phone number such as 5511900000001"), "text": str("Message text (up to 1024 characters)"),
			"header": str("Optional title above the text (up to 60 characters)"), "footer": str("Optional small text below (up to 60 characters)"),
			"buttons": map[string]any{"type": "array", "description": "1 to 3 buttons", "items": map[string]any{"type": "object",
				"properties": map[string]any{"id": str("Comes back in the reply"), "title": str("Shown on the button (up to 20 characters)")},
				"required":   []string{"id", "title"}}},
		},
		Required: []string{"to", "text", "buttons"}},
	{Name: "send_list", Description: "Send a text with a button that opens a list of up to 10 options (Cloud API instances only). The choice comes back as a list_reply message with the row id.",
		Method: "POST", Path: "/messages/list",
		Props: map[string]any{
			"to": str("Phone number such as 5511900000001"), "text": str("Message text (up to 1024 characters)"),
			"button": str("Label of the button that opens the list (up to 20 characters)"),
			"header": str("Optional title (up to 60 characters)"), "footer": str("Optional small text (up to 60 characters)"),
			"sections": map[string]any{"type": "array", "description": "1 to 10 sections, 10 rows in all", "items": map[string]any{"type": "object",
				"properties": map[string]any{"title": str("Section title (required with more than one section)"),
					"rows": map[string]any{"type": "array", "items": map[string]any{"type": "object",
						"properties": map[string]any{"id": str("Comes back in the reply"), "title": str("Up to 24 characters"), "description": str("Optional, up to 72 characters")},
						"required":   []string{"id", "title"}}}},
				"required": []string{"rows"}}},
		},
		Required: []string{"to", "text", "button", "sections"}},
	{Name: "send_location", Description: "Send a location (a pin on the map) with an optional name and address.",
		Method: "POST", Path: "/messages/location",
		Props: map[string]any{
			"to":       str("Phone number such as 5511900000001, or a group JID"),
			"latitude": map[string]any{"type": "number", "description": "Latitude, -90 to 90"}, "longitude": map[string]any{"type": "number", "description": "Longitude, -180 to 180"},
			"name": str("Optional name of the place"), "address": str("Optional address"),
		},
		Required: []string{"to", "latitude", "longitude"}},
	{Name: "send_poll", Description: "Send a poll to a person or a group (Web mode). Votes arrive as poll.vote events with the options chosen.",
		Method: "POST", Path: "/messages/poll",
		Props: map[string]any{
			"to": str("Phone number such as 5511900000001, or a group JID"), "name": str("The question (up to 255 characters)"),
			"options":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "2 to 12 different options (up to 100 characters each)"},
			"multiple": map[string]any{"type": "boolean", "description": "true lets each person pick several options"},
		},
		Required: []string{"to", "name", "options"}},
	{Name: "get_profile", Description: "The profile of this number: name, about text, photo URL and business details.",
		Method: "GET", Path: "/profile"},
	{Name: "list_templates", Description: "List the message templates of the WhatsApp Business Account (Cloud API instances with a wabaId): name, language, status and components.",
		Method: "GET", Path: "/templates"},
	{Name: "send_reaction", Description: "React to a message with an emoji (an empty emoji removes the reaction).",
		Method: "POST", Path: "/messages/reaction",
		Props: map[string]any{
			"chat": str("Chat of the message: phone number or group JID"), "messageId": str("WhatsApp message id"),
			"emoji":       str("One emoji, or empty to remove"),
			"fromMe":      map[string]any{"type": "boolean", "description": "true when the message was sent by this number"},
			"participant": str("In groups: who sent the message (as in the message.received event)"),
		},
		Required: []string{"chat", "messageId", "emoji"}},
	{Name: "edit_message", Description: "Edit the text of a message this number sent.",
		Method: "POST", Path: "/messages/edit",
		Props:    map[string]any{"chat": str("Chat of the message"), "messageId": str("WhatsApp message id"), "text": str("New text")},
		Required: []string{"chat", "messageId", "text"}},
	{Name: "delete_message", Description: "Delete a message for everyone.",
		Method: "POST", Path: "/messages/delete",
		Props: map[string]any{
			"chat": str("Chat of the message"), "messageId": str("WhatsApp message id"),
			"fromMe":      map[string]any{"type": "boolean", "description": "true when the message was sent by this number"},
			"participant": str("In groups, for a message of someone else (needs admin rights in the group)"),
		},
		Required: []string{"chat", "messageId"}},
	{Name: "check_numbers", Description: "Check which phone numbers have WhatsApp.",
		Method: "POST", Path: "/contacts/check",
		Props:    map[string]any{"numbers": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Phone numbers, digits only"}},
		Required: []string{"numbers"}},
	{Name: "mark_read", Description: "Mark messages of a chat as read (blue ticks for the sender).",
		Method: "POST", Path: "/chats/read",
		Props: map[string]any{
			"chat":        str("Phone number or group JID"),
			"messageIds":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"participant": str("In groups: who sent the messages"),
		},
		Required: []string{"chat", "messageIds"}},
	{Name: "send_presence", Description: `Show "typing…" or "recording audio…" in a chat, or stop showing it.`,
		Method: "POST", Path: "/chats/presence",
		Props: map[string]any{
			"to":    str("Phone number or group JID"),
			"state": map[string]any{"type": "string", "enum": []string{"composing", "recording", "paused"}},
		},
		Required: []string{"to", "state"}},
	{Name: "list_groups", Description: "List the groups this number is in.", Method: "GET", Path: "/groups"},
	{Name: "get_group", Description: "Details of a group: name, description, participants and admins.",
		Method: "GET", Path: "/groups/{jid}",
		Props: map[string]any{"jid": str("Group JID, ending in @g.us")}, Required: []string{"jid"}},
	{Name: "list_labels", Description: "WhatsApp Business labels of this number: id, name, color (0-19) and how many chats carry each.",
		Method: "GET", Path: "/labels"},
	{Name: "get_chat_labels", Description: "Labels on one chat.",
		Method: "GET", Path: "/chats/{jid}/labels",
		Props: map[string]any{"jid": str("Phone number or group JID")}, Required: []string{"jid"}},
	{Name: "label_chat", Description: "Put a WhatsApp Business label on a chat, or take it off (labeled: false). Use list_labels for the ids.",
		Method: "POST", Path: "/labels/{labelId}/chats",
		Props: map[string]any{
			"labelId": str("Label id, from list_labels"),
			"chat":    str("Phone number or group JID"),
			"labeled": map[string]any{"type": "boolean", "description": "false takes the label off (default true)"},
		},
		Required: []string{"labelId", "chat"}},
	{Name: "get_chat", Description: "How a chat is organized on this number: archived, pinned, muted (and until when).",
		Method: "GET", Path: "/chats/{jid}",
		Props: map[string]any{"jid": str("Phone number or group JID")}, Required: []string{"jid"}},
	{Name: "update_chat", Description: "Archive, pin, mute or mark a chat as unread on this number's devices (the other person sees nothing). Send only what changes.",
		Method: "PATCH", Path: "/chats/{jid}",
		Props: map[string]any{
			"jid":       str("Phone number or group JID"),
			"archived":  map[string]any{"type": "boolean", "description": "true archives, false unarchives (archiving also unpins)"},
			"pinned":    map[string]any{"type": "boolean", "description": "true pins, false unpins"},
			"muted":     map[string]any{"type": "boolean", "description": "true mutes, false unmutes"},
			"muteHours": map[string]any{"type": "integer", "description": "With muted: true, unmute after this many hours (1-8760); leave out to mute forever"},
			"unread":    map[string]any{"type": "boolean", "description": "true marks the chat as unread, false as read (no read receipts are sent)"},
		},
		Required: []string{"jid"}},
	{Name: "list_blocked", Description: "People this number blocked.", Method: "GET", Path: "/blocklist"},
	{Name: "get_privacy", Description: "Privacy settings of this number: who sees last seen, online, profile photo and about, read receipts, who may add it to groups, and whether unknown callers are silenced.",
		Method: "GET", Path: "/privacy"},
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// mcpCaller is who called: the admin, or the instance that owns the key.
type mcpCaller struct {
	admin    bool
	instance string
	header   string // the Authorization header, passed on to the REST routes
	scope    caller // a scoped key's limits (full for the admin and instance keys)
}

func (s *Server) mcp(w http.ResponseWriter, r *http.Request) {
	// DNS rebinding: a page in a browser must not reach a server on the user's network. The
	// Bearer key already stops it, but the protocol asks for the check anyway.
	if o := r.Header.Get("Origin"); o != "" {
		if u, err := url.Parse(o); err != nil || !strings.EqualFold(u.Host, r.Host) {
			writeError(w, http.StatusForbidden, "origin not allowed")
			return
		}
	}
	caller, ok := s.mcpAuth(w, r)
	if !ok {
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "request too large")
		return
	}
	if t := bytes.TrimSpace(raw); len(t) > 0 && t[0] == '[' {
		writeRPC(w, nil, nil, &rpcError{-32600, "batches are not supported"})
		return
	}
	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil || req.JSONRPC != "2.0" || req.Method == "" {
		writeRPC(w, nil, nil, &rpcError{-32700, "invalid JSON-RPC message"})
		return
	}
	// Notifications and responses from the client need no answer.
	if len(req.ID) == 0 || string(req.ID) == "null" {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &p)
		version := mcpLatestVersion
		for _, v := range mcpVersions {
			if v == p.ProtocolVersion {
				version = v
			}
		}
		instructions := "Tools to send and read WhatsApp through FireZAP API. Phone numbers are digits only " +
			"with country and area code (e.g. 5511900000001); groups are JIDs ending in @g.us. The server's " +
			"sending limits apply; a 429 error says when to try again."
		if caller.admin {
			instructions += ` With the admin key, pass the instance id in the "instance" argument (see list_instances).`
		}
		writeRPC(w, req.ID, map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": "firezap-api", "title": "FireZAP API", "version": Version},
			"instructions":    instructions,
		}, nil)
	case "ping":
		writeRPC(w, req.ID, map[string]any{}, nil)
	case "tools/list":
		writeRPC(w, req.ID, map[string]any{"tools": toolList(caller.admin, caller.scope)}, nil)
	case "tools/call":
		var p struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			writeRPC(w, req.ID, nil, &rpcError{-32602, "invalid params"})
			return
		}
		result, rerr := s.callTool(r, caller, p.Name, p.Arguments)
		writeRPC(w, req.ID, result, rerr)
	default:
		writeRPC(w, req.ID, nil, &rpcError{-32601, "method not found: " + req.Method})
	}
}

// mcpAuth identifies the caller by its Bearer key, as the REST routes do.
func (s *Server) mcpAuth(w http.ResponseWriter, r *http.Request) (mcpCaller, bool) {
	header := r.Header.Get("Authorization")
	token := auth.BearerToken(header)
	if token == "" {
		writeError(w, http.StatusUnauthorized, "missing API key")
		return mcpCaller{}, false
	}
	if s.refuseBlocked(w, r) {
		return mcpCaller{}, false
	}
	if auth.Equal(token, s.adminKey) {
		s.guard.ok(clientAddr(r))
		return mcpCaller{admin: true, header: header, scope: caller{full: true}}, true
	}
	rec, err := s.store.GetByKeyHash(r.Context(), auth.HashKey(token))
	if err == nil {
		s.guard.ok(clientAddr(r))
		return mcpCaller{instance: rec.ID, header: header, scope: caller{full: true}}, true
	}
	if !errors.Is(err, store.ErrNotFound) {
		s.fail(w, err)
		return mcpCaller{}, false
	}
	// A scoped key: the tools it may not use are left out of tools/list, and the REST routes
	// behind the tools enforce its limits on every call.
	k, kerr := s.store.KeyByHash(r.Context(), auth.HashKey(token))
	if kerr != nil {
		s.authFailed(r)
		writeError(w, http.StatusUnauthorized, "invalid API key")
		return mcpCaller{}, false
	}
	s.guard.ok(clientAddr(r))
	return mcpCaller{instance: k.Instance, header: header, scope: caller{keyID: k.ID, access: k.Access, chats: k.Chats}}, true
}

// toolPattern is the route pattern behind a tool, as registered in the router.
func toolPattern(t mcpTool) string {
	if t.AdminOnly {
		return t.Method + " " + t.Path
	}
	return t.Method + " /instances/{id}" + t.Path
}

// toolList describes the tools the caller can use.
func toolList(admin bool, scope caller) []map[string]any {
	out := []map[string]any{}
	for _, t := range mcpTools {
		if t.AdminOnly && !admin {
			continue
		}
		if !scope.full {
			need, ok := routeAccess[toolPattern(t)]
			if !ok || !scope.can(need) || (len(scope.chats) > 0 && chatBlind[toolPattern(t)]) {
				continue
			}
		}
		props := map[string]any{}
		for k, v := range t.Props {
			props[k] = v
		}
		required := append([]string{}, t.Required...)
		if admin && !t.AdminOnly {
			props["instance"] = str("Instance id (see list_instances)")
			required = append([]string{"instance"}, required...)
		}
		schema := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
		if len(required) > 0 {
			schema["required"] = required
		}
		ann := map[string]any{"readOnlyHint": t.Method == "GET", "openWorldHint": true}
		if t.Method != "GET" {
			ann["destructiveHint"] = t.Name == "delete_message" || t.Name == "edit_message"
		}
		out = append(out, map[string]any{"name": t.Name, "description": t.Description, "inputSchema": schema, "annotations": ann})
	}
	return out
}

// callTool runs a tool through its REST route. Errors of the route (bad number, not connected,
// sending limit) come back as a tool result with isError, which is what the model should see;
// a JSON-RPC error is only for a call that cannot be made at all.
func (s *Server) callTool(r *http.Request, caller mcpCaller, name string, args map[string]any) (any, *rpcError) {
	var tool *mcpTool
	for i := range mcpTools {
		if mcpTools[i].Name == name {
			tool = &mcpTools[i]
		}
	}
	if tool == nil || (tool.AdminOnly && !caller.admin) {
		return nil, &rpcError{-32602, "unknown tool: " + name}
	}
	if need, ok := routeAccess[toolPattern(*tool)]; !caller.scope.full && (!ok || !caller.scope.can(need)) {
		return nil, &rpcError{-32602, "unknown tool: " + name}
	}
	if args == nil {
		args = map[string]any{}
	}
	path := tool.Path
	if !tool.AdminOnly {
		id := caller.instance
		if caller.admin {
			id, _ = args["instance"].(string)
			if strings.TrimSpace(id) == "" {
				return toolError("the instance argument is required with the admin key"), nil
			}
		} else if v, ok := args["instance"].(string); ok && v != "" && v != id {
			return toolError("this key belongs to another instance"), nil
		}
		delete(args, "instance")
		path = "/instances/" + url.PathEscape(id) + path
	}
	for k := range tool.Props {
		ph := "{" + k + "}"
		if !strings.Contains(path, ph) {
			continue
		}
		v, _ := args[k].(string)
		if strings.TrimSpace(v) == "" {
			return toolError(k + " is required"), nil
		}
		path = strings.Replace(path, ph, url.PathEscape(v), 1)
		delete(args, k)
	}
	for k := range args {
		if _, known := tool.Props[k]; !known {
			return toolError("unknown argument: " + k), nil
		}
	}

	var body io.Reader = http.NoBody
	if tool.Method != "GET" {
		b, _ := json.Marshal(args)
		body = bytes.NewReader(b)
	}
	inner, err := http.NewRequestWithContext(r.Context(), tool.Method, path, body)
	if err != nil {
		return toolError("invalid argument"), nil
	}
	inner.Header.Set("Authorization", caller.header)
	inner.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.routes.ServeHTTP(rec, inner)

	text := strings.TrimSpace(rec.Body.String())
	result := map[string]any{"content": []map[string]any{{"type": "text", "text": text}}}
	if rec.Code >= 400 {
		result["isError"] = true
	} else if json.Valid([]byte(text)) && strings.HasPrefix(text, "{") {
		result["structuredContent"] = json.RawMessage(text)
	}
	return result, nil
}

func toolError(msg string) map[string]any {
	b, _ := json.Marshal(map[string]string{"error": msg, "code": codeInvalidRequest})
	return map[string]any{"content": []map[string]any{{"type": "text", "text": string(b)}}, "isError": true}
}

func writeRPC(w http.ResponseWriter, id json.RawMessage, result any, rerr *rpcError) {
	msg := map[string]any{"jsonrpc": "2.0", "id": id}
	if len(id) == 0 {
		msg["id"] = nil
	}
	if rerr != nil {
		msg["error"] = rerr
	} else {
		msg["result"] = result
	}
	writeJSON(w, http.StatusOK, msg)
}
