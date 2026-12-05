package mcpclient

import "encoding/json"

type ErrorDoc struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

// Envelope rebuilds the rk JSON envelope that the server splits into MCP
// text content and the isError flag.
func (r Result) Envelope() (ok bool, result json.RawMessage, errDoc *ErrorDoc) {
	if !r.IsError {
		text := json.RawMessage(r.Text)
		if json.Valid(text) {
			return true, text, nil
		}
		encoded, _ := json.Marshal(r.Text)
		return true, encoded, nil
	}

	doc := &ErrorDoc{Code: "operational", Message: r.Text}
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(r.Text), &fields) != nil {
		return false, nil, doc
	}
	var message *string
	if json.Unmarshal(fields["message"], &message) == nil && message != nil {
		doc.Message = *message
		var code string
		if json.Unmarshal(fields["code"], &code) == nil && code == "usage" {
			doc.Code = "usage"
		}
		_ = json.Unmarshal(fields["hint"], &doc.Hint)
		_ = json.Unmarshal(fields["reason"], &doc.Reason)
	}
	return false, nil, doc
}
