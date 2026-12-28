package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	rivetctx "github.com/djtouchette/rivet/internal/context"
)

const modernMeta = `{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientInfo":{"name":"modern-client","version":"1"},"io.modelcontextprotocol/clientCapabilities":{"elicitation":{"form":{}}}}`

// modernCall sends one 2026-07-28 request. params are the fields beside _meta,
// as JSON without the braces.
func modernCall(t *testing.T, s *Server, method, meta, params string) (map[string]interface{}, *RPCError) {
	t.Helper()
	if params != "" {
		params = "," + params
	}
	resp := call(t, s, `{"jsonrpc":"2.0","id":1,"method":"`+method+`","params":{"_meta":`+meta+params+`}}`)
	if resp.Error != nil {
		return nil, resp.Error
	}
	var m map[string]interface{}
	unmarshalResult(t, resp, &m)
	return m, nil
}

func TestModernResultsCarryRequiredFields(t *testing.T) {
	s := newTestServer(t)
	for _, c := range []struct {
		method, params string
		cacheable      bool
	}{
		{"server/discover", "", true},
		{"tools/list", "", true},
		{"resources/list", "", true},
		{"resources/read", `"uri":"rivet://context/domains/billing"`, true},
		{"tools/call", `"name":"rivet.context-list"`, false},
	} {
		// No initialize: the first request on the connection may be any of these.
		r, rerr := modernCall(t, s, c.method, modernMeta, c.params)
		if rerr != nil {
			t.Fatalf("%s: %+v", c.method, rerr)
		}
		if r["resultType"] != "complete" {
			t.Errorf("%s: resultType = %v", c.method, r["resultType"])
		}
		info, _ := r["_meta"].(map[string]interface{})[metaServerInfo].(map[string]interface{})
		if info["name"] != "rivet" || info["version"] != "test" {
			t.Errorf("%s: serverInfo = %v", c.method, info)
		}
		_, ttl := r["ttlMs"].(float64)
		if ttl != c.cacheable || (r["cacheScope"] == "private") != c.cacheable {
			t.Errorf("%s: caching hints = %v / %v, want present=%v", c.method, r["ttlMs"], r["cacheScope"], c.cacheable)
		}
	}
}

func TestModernDiscover(t *testing.T) {
	s := newTestServer(t)
	r, rerr := modernCall(t, s, "server/discover", modernMeta, "")
	if rerr != nil {
		t.Fatal(rerr)
	}
	versions := r["supportedVersions"].([]interface{})
	if versions[0] != "2026-07-28" || versions[1] != "2025-11-25" {
		t.Errorf("supportedVersions = %v", versions)
	}
	caps := r["capabilities"].(map[string]interface{})
	if caps["tools"] == nil || caps["resources"] == nil {
		t.Errorf("capabilities = %v", caps)
	}
	if !strings.Contains(r["instructions"].(string), "rivet.intent") {
		t.Errorf("instructions = %v", r["instructions"])
	}
}

func TestModernErrors(t *testing.T) {
	s := newTestServer(t)
	noCaps := `{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}`
	noVersion := `{"io.modelcontextprotocol/clientCapabilities":{}}`
	future := strings.Replace(modernMeta, "2026-07-28", "2099-01-01", 1)
	for _, c := range []struct {
		name, method, meta, params string
		code                       int
	}{
		{"no capabilities", "tools/list", noCaps, "", -32602},
		{"no version", "tools/list", noVersion, "", -32602},
		{"discover without metadata", "server/discover", `{}`, "", -32602},
		{"unknown version", "tools/list", future, "", -32022},
		{"ping was removed", "ping", modernMeta, "", -32601},
		{"missing resource", "resources/read", modernMeta, `"uri":"rivet://nope"`, -32602},
		{"unknown tool", "tools/call", modernMeta, `"name":"recon.grep"`, -32602},
	} {
		_, rerr := modernCall(t, s, c.method, c.meta, c.params)
		if rerr == nil || rerr.Code != c.code {
			t.Errorf("%s: error = %+v, want code %d", c.name, rerr, c.code)
			continue
		}
		if c.code == -32022 {
			data, _ := json.Marshal(rerr.Data)
			if !strings.Contains(string(data), `"requested":"2099-01-01"`) || !strings.Contains(string(data), `"supported":["2026-07-28"`) {
				t.Errorf("unsupported-version data = %s", data)
			}
		}
	}
}

// Both eras can share a process, and neither leaks into the other: a modern
// request states its own capabilities, whatever initialize said before it.
func TestErasDoNotShareClientState(t *testing.T) {
	s, _, name := approveProject(t)
	call(t, s, `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{"elicitation":{}},"clientInfo":{"name":"legacy"}}}`)

	bare := `{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}`
	_, rerr := modernCall(t, s, "tools/call", bare, `"name":"rivet.intent-approve","arguments":{"proposal":"`+name+`"}`)
	if rerr == nil || rerr.Code != -32021 {
		t.Fatalf("error = %+v, want the missing-capability error", rerr)
	}
	data, _ := json.Marshal(rerr.Data)
	if string(data) != `{"requiredCapabilities":{"elicitation":{"form":{}}}}` {
		t.Errorf("data = %s", data)
	}
	if s.client.name != "legacy" || !s.client.elicitation {
		t.Errorf("a modern request changed the handshake client: %+v", s.client)
	}

	resp := call(t, s, `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{"_meta":{"progressToken":1}}}`)
	if b, _ := json.Marshal(resp.Result); strings.Contains(string(b), "resultType") {
		t.Error("a handshake-era request got a 2026-07-28 result")
	}
}

// modernAsk calls rivet.intent-approve and returns the requestState of the
// prompt it answers with.
func modernAsk(t *testing.T, s *Server, name string) string {
	t.Helper()
	r, rerr := modernCall(t, s, "tools/call", modernMeta, `"name":"rivet.intent-approve","arguments":{"proposal":"`+name+`"}`)
	if rerr != nil {
		t.Fatal(rerr)
	}
	if r["resultType"] != "input_required" {
		t.Fatalf("expected the call to ask the person, got %v", r)
	}
	ask := r["inputRequests"].(map[string]interface{})["approval"].(map[string]interface{})
	params := ask["params"].(map[string]interface{})
	if ask["method"] != "elicitation/create" || params["mode"] != "form" || !strings.Contains(params["message"].(string), "+ - **BIL-002** Credit notes never exceed the invoice.") {
		t.Fatalf("prompt = %v", ask)
	}
	return r["requestState"].(string)
}

func modernAnswer(t *testing.T, s *Server, name, state, responses string) (string, *RPCError) {
	t.Helper()
	p := `"name":"rivet.intent-approve","arguments":{"proposal":"` + name + `"},"requestState":"` + state + `"`
	if responses != "" {
		p += `,"inputResponses":` + responses
	}
	r, rerr := modernCall(t, s, "tools/call", modernMeta, p)
	if rerr != nil {
		return "", rerr
	}
	if r["resultType"] == "input_required" {
		return "asked again", nil
	}
	return r["content"].([]interface{})[0].(map[string]interface{})["text"].(string), nil
}

const yes = `{"approval":{"action":"accept","content":{"approve":true}}}`

// rivet:intent CTX-004
func TestModernApprovalRoundTrip(t *testing.T) {
	s, root, name := approveProject(t)
	before := billingDoc(t, root)

	for _, c := range []struct{ name, responses, say string }{
		{"declined", `{"approval":{"action":"decline"}}`, "declined"},
		{"dismissed", `{"approval":{"action":"cancel"}}`, "dismissed"},
		{"answered no", `{"approval":{"action":"accept","content":{"approve":false}}}`, "declined"},
		{"accepted without an answer", `{"approval":{"action":"accept"}}`, "no answer to the approval question"},
		{"nothing answered", "", "asked again"},
	} {
		text, rerr := modernAnswer(t, s, name, modernAsk(t, s, name), c.responses)
		if rerr != nil || !strings.Contains(text, c.say) {
			t.Errorf("%s: %q %+v, want %q", c.name, text, rerr, c.say)
		}
		if billingDoc(t, root) != before {
			t.Fatalf("%s: applied", c.name)
		}
	}

	text, rerr := modernAnswer(t, s, name, modernAsk(t, s, name), yes)
	if rerr != nil || !strings.Contains(text, "is now a ratified rule") || !strings.Contains(text, "confirmed in modern-client") {
		t.Fatalf("approve: %q %+v", text, rerr)
	}
	if !strings.Contains(billingDoc(t, root), "**BIL-002**") {
		t.Fatal("rule not written")
	}
}

// An answer counts only against a prompt the person was shown, once.
//
// rivet:intent CTX-004
func TestModernApprovalRejectsAnswersToNoPrompt(t *testing.T) {
	s, root, name := approveProject(t)
	before := billingDoc(t, root)

	if _, rerr := modernAnswer(t, s, name, "forged", yes); rerr == nil || rerr.Code != -32602 {
		t.Errorf("forged state: %+v", rerr)
	}
	if _, rerr := modernCall(t, s, "tools/call", modernMeta, `"name":"rivet.intent-approve","arguments":{"proposal":"`+name+`"},"inputResponses":`+yes); rerr == nil {
		t.Error("an answer with no prompt was accepted")
	}
	// The model writes arguments, so an answer there is just another argument.
	r, _ := modernCall(t, s, "tools/call", modernMeta, `"name":"rivet.intent-approve","arguments":{"proposal":"`+name+`","approve":true,"requestState":"x","inputResponses":`+yes+`}`)
	if r["resultType"] != "input_required" {
		t.Errorf("answer in tool arguments: %v", r)
	}

	state := modernAsk(t, s, name)
	if _, rerr := modernAnswer(t, s, "another-proposal", state, yes); rerr == nil {
		t.Error("an answer about one proposal approved another")
	}
	state = modernAsk(t, s, name)
	if _, rerr := modernAnswer(t, s, name, state, `{"approval":{"action":"decline"}}`); rerr != nil {
		t.Fatal(rerr)
	}
	if _, rerr := modernAnswer(t, s, name, state, yes); rerr == nil {
		t.Error("a declined prompt was answered again")
	}

	state = modernAsk(t, s, name)
	s.approvals[state].expires = s.approvals[state].expires.Add(-2 * approvalLifetime)
	if _, rerr := modernAnswer(t, s, name, state, yes); rerr == nil {
		t.Error("an expired prompt was answered")
	}

	if billingDoc(t, root) != before {
		t.Fatal("something was approved")
	}
}

// The person approved the text they saw. A draft rewritten, or rejected, while
// the prompt was open is not that text.
//
// rivet:intent CTX-004
func TestModernApprovalRefusesADraftChangedDuringReview(t *testing.T) {
	s, root, name := approveProject(t)
	before := billingDoc(t, root)
	path := filepath.Join(root, rivetctx.IntentDir, rivetctx.IntentProposalsSubdir, name+".md")

	state := modernAsk(t, s, name)
	draft, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(draft), "never exceed", "may exceed", 1)), 0644); err != nil {
		t.Fatal(err)
	}
	if text, _ := modernAnswer(t, s, name, state, yes); !strings.Contains(text, "changed or was decided elsewhere") {
		t.Errorf("edited draft: %q", text)
	}

	if err := os.WriteFile(path, draft, 0644); err != nil {
		t.Fatal(err)
	}
	state = modernAsk(t, s, name)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if text, _ := modernAnswer(t, s, name, state, yes); !strings.Contains(text, "changed or was decided elsewhere") {
		t.Errorf("withdrawn draft: %q", text)
	}
	if billingDoc(t, root) != before {
		t.Fatal("applied")
	}
}
