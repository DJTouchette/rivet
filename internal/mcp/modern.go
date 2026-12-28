package mcp

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// MCP 2026-07-28 dropped the initialize handshake. Every request now carries
// its protocol version and client capabilities in params._meta, results say
// what kind of result they are, and a server that needs something from the
// person returns an "input_required" result the client answers by retrying the
// call — it may no longer send the client a request of its own.
//
// Rivet serves both eras from one process. A request carrying the per-request
// _meta is handled here, statelessly; anything else follows the handshake-era
// path in client.go.

// modernProtocolVersion is the per-request-metadata revision this server speaks.
const modernProtocolVersion = "2026-07-28"

// _meta keys defined by the protocol.
const (
	metaProtocolVersion    = "io.modelcontextprotocol/protocolVersion"
	metaClientCapabilities = "io.modelcontextprotocol/clientCapabilities"
	metaClientInfo         = "io.modelcontextprotocol/clientInfo"
	metaServerInfo         = "io.modelcontextprotocol/serverInfo"
)

// JSON-RPC error codes.
const (
	codeInvalidParams      = -32602
	codeResourceNotFound   = -32002 // handshake-era revisions only; now codeInvalidParams
	codeMissingCapability  = -32021
	codeUnsupportedVersion = -32022
)

// supportedVersions lists every revision this server speaks, newest first.
func supportedVersions() []string {
	return append([]string{modernProtocolVersion}, supportedProtocolVersions...)
}

func requestMeta(req *Request) map[string]json.RawMessage {
	var p struct {
		Meta map[string]json.RawMessage `json:"_meta"`
	}
	if json.Unmarshal(req.Params, &p) != nil {
		return nil
	}
	return p.Meta
}

// isModern reports whether a request opens in the per-request-metadata era.
// Any one of the keys is enough: a request with some of them but not all is a
// malformed modern request, not a legacy one.
func isModern(req *Request, meta map[string]json.RawMessage) bool {
	if req.Method == "server/discover" {
		return true
	}
	for _, k := range []string{metaProtocolVersion, metaClientCapabilities, metaClientInfo} {
		if _, ok := meta[k]; ok {
			return true
		}
	}
	return false
}

// handleModern serves one 2026-07-28 request. Nothing it learns about the
// client outlives the request.
func (s *Server) handleModern(req *Request, meta map[string]json.RawMessage) *Response {
	var version string
	if err := json.Unmarshal(meta[metaProtocolVersion], &version); err != nil || version == "" {
		return rpcError(req, codeInvalidParams, "Invalid params: _meta."+metaProtocolVersion+" is required", nil)
	}
	if version != modernProtocolVersion {
		return rpcError(req, codeUnsupportedVersion, "Unsupported protocol version", map[string]interface{}{
			"supported": supportedVersions(),
			"requested": version,
		})
	}
	var caps map[string]json.RawMessage
	if err := json.Unmarshal(meta[metaClientCapabilities], &caps); err != nil || caps == nil {
		return rpcError(req, codeInvalidParams, "Invalid params: _meta."+metaClientCapabilities+" is required", nil)
	}
	var info clientInfo
	_ = json.Unmarshal(meta[metaClientInfo], &info) // optional, and only ever displayed

	req.modern = true
	req.client = clientState{
		version:     version,
		elicitation: offersFormElicitation(caps["elicitation"]),
		name:        info.displayName(),
	}

	var resp *Response
	switch req.Method {
	case "server/discover":
		resp = &Response{JSONRPC: "2.0", ID: req.ID, Result: discoverResult{
			SupportedVersions: supportedVersions(),
			Capabilities:      s.capabilities(),
			Instructions:      serverInstructions,
		}}
	case "tools/list":
		resp = s.handleToolsList(req)
	case "tools/call":
		resp = s.handleToolsCall(req)
	case "resources/list":
		resp = s.handleResourcesList(req)
	case "resources/read":
		resp = s.handleResourcesRead(req)
	default: // including ping and initialize, which this revision removed
		return methodNotFound(req)
	}
	return s.modernResult(req, resp)
}

type discoverResult struct {
	SupportedVersions []string           `json:"supportedVersions"`
	Capabilities      serverCapabilities `json:"capabilities"`
	Instructions      string             `json:"instructions,omitempty"`
}

// offersFormElicitation reads a client's elicitation capability. An empty
// object means form mode; a client offering only url mode can't show a form.
func offersFormElicitation(raw json.RawMessage) bool {
	var modes map[string]json.RawMessage
	if raw == nil || json.Unmarshal(raw, &modes) != nil || modes == nil {
		return false
	}
	_, form := modes["form"]
	return form || len(modes) == 0
}

// cacheTTL gives the freshness hint for the results the spec requires one on.
// The tool set is fixed for the life of the process, but a client may keep a
// cached list across restarts, so it is short. Documents and pins change under
// a running server (an approval rewrites an intent doc), so they are always
// revalidated.
var cacheTTL = map[string]time.Duration{
	"server/discover": 5 * time.Minute,
	"tools/list":      5 * time.Minute,
	"resources/list":  0,
	"resources/read":  0,
}

// modernResult adds the fields 2026-07-28 requires on a result: its type, who
// answered, and caching hints where the method calls for them.
func (s *Server) modernResult(req *Request, resp *Response) *Response {
	if resp == nil || resp.Error != nil {
		return resp
	}
	data, err := json.Marshal(resp.Result)
	fields := map[string]json.RawMessage{}
	if err == nil {
		err = json.Unmarshal(data, &fields)
	}
	if err != nil {
		return rpcError(req, -32603, "Internal error: "+err.Error(), nil)
	}
	set := func(key string, v interface{}) {
		raw, _ := json.Marshal(v)
		fields[key] = raw
	}
	if _, ok := fields["resultType"]; !ok {
		set("resultType", "complete")
	}
	set("_meta", map[string]interface{}{metaServerInfo: serverInfo{Name: "rivet", Version: s.version}})
	if ttl, ok := cacheTTL[req.Method]; ok {
		set("ttlMs", ttl.Milliseconds())
		set("cacheScope", "private") // tools and docs are this project's own
	}
	return &Response{JSONRPC: "2.0", ID: req.ID, Result: fields}
}

func rpcError(req *Request, code int, msg string, data interface{}) *Response {
	return &Response{JSONRPC: "2.0", ID: req.ID, Error: &RPCError{Code: code, Message: msg, Data: data}}
}

func methodNotFound(req *Request) *Response {
	return rpcError(req, -32601, fmt.Sprintf("Method not found: %s", req.Method), nil)
}

// ---------------------------------------------------------------------------
// Multi-round-trip approval
// ---------------------------------------------------------------------------

// approvalKey names the one question rivet.intent-approve asks.
const approvalKey = "approval"

// approvalLifetime is how long a person has to answer before the agent has to
// ask again.
const approvalLifetime = time.Hour

type inputRequiredResult struct {
	ResultType    string                  `json:"resultType"`
	InputRequests map[string]inputRequest `json:"inputRequests"`
	RequestState  string                  `json:"requestState"`
}

type inputRequest struct {
	Method string                 `json:"method"`
	Params map[string]interface{} `json:"params"`
}

// inputAnswers are the fields a client adds to params when it retries a call
// with the person's answers. They sit beside the tool arguments, not in them:
// a model writes arguments and has no way to set these.
type inputAnswers struct {
	RequestState   *string                    `json:"requestState"`
	InputResponses map[string]json.RawMessage `json:"inputResponses"`
}

// askInResult returns the approval form as an input_required result. The state
// handed to the client is a random, single-use handle to a.
func (s *Server) askInResult(req *Request, a *approval) *Response {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return s.textResult(req, "Not approved: could not ask the user ("+err.Error()+"). Nothing changed.", true)
	}
	state := hex.EncodeToString(buf)
	now := time.Now()
	for k, p := range s.approvals {
		if now.After(p.expires) {
			delete(s.approvals, k)
		}
	}
	if s.approvals == nil {
		s.approvals = map[string]*approval{}
	}
	a.expires = now.Add(approvalLifetime)
	s.approvals[state] = a

	return &Response{JSONRPC: "2.0", ID: req.ID, Result: inputRequiredResult{
		ResultType: "input_required",
		InputRequests: map[string]inputRequest{approvalKey: {
			Method: "elicitation/create",
			Params: map[string]interface{}{"mode": "form", "message": a.message(s.intentRoot), "requestedSchema": approvalSchema(a.plan.RuleID)},
		}},
		RequestState: state,
	}}
}

// takeAnswer matches a retried call to the prompt it answers. Answers count
// only against a prompt this server issued, for this proposal, once: without
// that a client bug could approve a change nobody was shown. a is nil when the
// call is a fresh one; res is nil when the client answered nothing, in which
// case the person has to be asked again.
//
// rivet:intent CTX-004
func (s *Server) takeAnswer(req *Request, proposal string) (a *approval, res *ElicitResult, fail *Response) {
	var in inputAnswers
	if err := json.Unmarshal(req.Params, &in); err != nil {
		return nil, nil, rpcError(req, codeInvalidParams, "Invalid params: "+err.Error(), nil)
	}
	if in.RequestState == nil && len(in.InputResponses) == 0 {
		return nil, nil, nil
	}
	if in.RequestState != nil {
		a = s.approvals[*in.RequestState]
		delete(s.approvals, *in.RequestState)
	}
	if a == nil || time.Now().After(a.expires) || a.ref != proposal {
		return nil, nil, rpcError(req, codeInvalidParams,
			"Not approved: this answers no open approval prompt (expired, already answered, or for another proposal). Nothing changed; call rivet.intent-approve again to ask the user.", nil)
	}
	raw, ok := in.InputResponses[approvalKey]
	if !ok {
		return a, nil, nil
	}
	res = &ElicitResult{}
	if err := json.Unmarshal(raw, res); err != nil {
		return nil, nil, rpcError(req, codeInvalidParams, "Invalid params: malformed input response: "+err.Error(), nil)
	}
	res.Action = strings.TrimSpace(res.Action)
	return a, res, nil
}
