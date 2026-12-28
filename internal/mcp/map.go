package mcp

import (
	"errors"

	rivetctx "github.com/djtouchette/rivet/internal/context"
)

// handleMap answers rivet.map. A project that couldn't be read is an error,
// never an empty map: "no domains" and "could not look" lead an agent to very
// different conclusions.
func (s *Server) handleMap(req *Request) *Response {
	text, err := s.projectMap()
	if err != nil {
		return textResult(req, "Could not build the project map: "+err.Error(), true)
	}
	return textResult(req, text, false)
}

func (s *Server) projectMap() (string, error) {
	if s.codeIndex == nil {
		return "", errors.New("this server has no code index")
	}
	docs, err := rivetctx.Load(s.contextDir)
	if err != nil {
		return "", err
	}
	code, err := s.codeIndex()
	if err != nil {
		return "", err
	}
	st := rivetctx.BuildStructure(docs, code)
	if len(st.Domains) == 0 {
		return "This project has no domain docs yet, so there is nothing to map. `rivet context scaffold` writes a starter doc per source directory.", nil
	}
	return st.Map(), nil
}

func textResult(req *Request, text string, isError bool) *Response {
	return &Response{JSONRPC: "2.0", ID: req.ID, Result: ToolCallResult{
		Content: []ContentItem{{Type: "text", Text: text}},
		IsError: isError,
	}}
}
