package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"regexp"
	"strings"
)

const version = "0.2.0"
const maxFields = 32

type obj = map[string]any
type request struct {
	Name      string   `json:"name"`
	Names     []string `json:"names"`
	Directory string   `json:"directory"`
	File      string   `json:"file"`
	Target    string   `json:"target"`
	Repo      string   `json:"repo"`
	Language  string   `json:"language"`
}

func (r request) fields() []string {
	if r.Names != nil {
		return r.Names
	}
	return []string{r.Name}
}

type promptFunc func(request) ([]string, string)
type uploadFunc func(context.Context, request, string) bool

func main() {
	if len(os.Args) != 2 {
		os.Exit(1)
	}
	switch os.Args[1] {
	case "guard":
		guard(os.Stdin, os.Stdout)
	case "serve":
		serve(os.Stdin, os.Stdout, dialog, upload)
	default:
		os.Exit(1)
	}
}

func guard(input io.Reader, out io.Writer) {
	var p struct {
		Prompt *string `json:"prompt"`
	}
	b, err := io.ReadAll(io.LimitReader(input, 4<<20+1))
	if err != nil || len(b) > 4<<20 || json.Unmarshal(b, &p) != nil || p.Prompt == nil {
		json.NewEncoder(out).Encode(obj{"decision": "block", "reason": "Secret Drop could not check this message."})
		return
	}
	if suspicious(*p.Prompt) {
		json.NewEncoder(out).Encode(obj{"decision": "block", "reason": "Secret Drop: похоже на секрет. Удалите значение и запросите скрытое окно. Remove the value and use Secret Drop."})
	}
}

// Token families adapted from secret-drop/hooks/lib.ts. Never echo a match.
var known = regexp.MustCompile(strings.Join([]string{
	`sk-ant-[\w-]{20,}|sk-[\w-]{32,}|gh[pousr]_[[:alnum:]]{36,}|github_pat_\w{40,}|glpat-[\w-]{20,}`,
	`(?:AKIA|ASIA)[0-9A-Z]{16}|AIza[\w-]{35}|(?:sk|rk)_(?:live|test)_[[:alnum:]]{16,}`,
	`sk_[[:alnum:]]{24,}|(?:gsk_|xai-|pplx-|y0_)[\w-]{40,}|(?:r8_|AQVN)[\w-]{30,}|npm_\w{36}`,
	`xox[abprs]-[\w-]{10,}|\d{8,10}:AA[\w-]{33}|sbp_[a-f0-9]{40}|sb_secret_[\w-]{20,}|hf_\w{34,}`,
	`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----|://[^\s/:@]+:[^\s/@]+@`,
}, "|"))
var assigned = regexp.MustCompile(`(?i)(?:api[ _-]?key|key|token|secret|password|passwd|ключ(?:ик)?|токен|секрет|пароль)[^\n:=]{0,24}(?:[:=]|->|→)\s*["'«]?([^\s"'<>]{8,})`)
var variableRef = regexp.MustCompile(`^(?:\$\{?\w+\}?|[A-Z_][A-Z0-9_]*_[A-Z0-9_]+)$`)

func suspicious(s string) bool {
	if known.MatchString(s) {
		return true
	}
	for _, m := range assigned.FindAllStringSubmatch(s, -1) {
		if !variableRef.MatchString(m[1]) {
			return true
		}
	}
	return false
}

func tool() obj {
	return obj{"name": "request_secret", "description": "Open ONE local masked Secret Drop window. For multiple credentials with the same destination, call once with names (an array of variable names). For one credential use name. Supply exactly one of name or names. Never send a value in arguments, ask for it in chat, inspect the window, or read back secrets. GitHub requires explicit consent.",
		"inputSchema": obj{"type": "object", "additionalProperties": false, "required": []string{"directory"},
			"properties": obj{
				"name":      obj{"type": "string", "pattern": namePattern.String(), "description": "One variable name. Omit when using names."},
				"names":     obj{"type": "array", "minItems": 1, "maxItems": maxFields, "uniqueItems": true, "items": obj{"type": "string", "pattern": namePattern.String()}, "description": "All variable names for one destination, in display order. Never include values."},
				"directory": obj{"type": "string", "description": "Absolute path to the current local project directory."},
				"target":    obj{"type": "string", "enum": []string{"env", "github", "both"}, "default": "env"},
				"file":      obj{"type": "string", "description": "Basename .env or .env.suffix. Default .env."},
				"repo":      obj{"type": "string", "description": "Explicit github.com owner/repo for github or both."},
				"language":  obj{"type": "string", "enum": []string{"ru", "en"}, "description": "User's language. Default ru."},
			}}}
}

func serve(in io.Reader, out io.Writer, ask promptFunc, send uploadFunc) {
	scan := bufio.NewScanner(in)
	scan.Buffer(make([]byte, 4096), 1<<20)
	enc := json.NewEncoder(out)
	for scan.Scan() {
		var rpc struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(scan.Bytes(), &rpc) != nil || len(rpc.ID) == 0 {
			continue
		}
		reply := obj{"jsonrpc": "2.0", "id": rpc.ID}
		switch rpc.Method {
		case "initialize":
			var init struct{ ProtocolVersion string }
			json.Unmarshal(rpc.Params, &init)
			v := init.ProtocolVersion
			switch v {
			case "2024-11-05", "2025-03-26", "2025-06-18", "2025-11-25":
			default:
				v = "2025-11-25"
			}
			reply["result"] = obj{"protocolVersion": v, "serverInfo": obj{"name": "secret-drop", "version": version}, "capabilities": obj{"tools": obj{}}}
		case "ping":
			reply["result"] = obj{}
		case "tools/list":
			reply["result"] = obj{"tools": []obj{tool()}}
		case "tools/call":
			var call struct {
				Name      string
				Arguments json.RawMessage
			}
			var req request
			if json.Unmarshal(rpc.Params, &call) != nil || call.Name != "request_secret" {
				reply["error"] = obj{"code": -32602, "message": "Unknown tool"}
			} else {
				dec := json.NewDecoder(bytes.NewReader(call.Arguments))
				dec.DisallowUnknownFields()
				msg, failed := "Invalid parameters. Send names and destinations only.", true
				if dec.Decode(&req) == nil && req.validate() {
					msg, failed = handle(req, ask, send)
				}
				reply["result"] = obj{"content": []obj{{"type": "text", "text": msg}}, "isError": failed}
			}
		default:
			reply["error"] = obj{"code": -32601, "message": "Method not found"}
		}
		if enc.Encode(reply) != nil {
			return
		}
	}
}
