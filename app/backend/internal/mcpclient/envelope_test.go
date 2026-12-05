package mcpclient

import (
	"reflect"
	"testing"
)

func TestEnvelope(t *testing.T) {
	tests := []struct {
		name   string
		reply  Result
		result string
		doc    *ErrorDoc
	}{
		{"JSON", Result{Text: `{"a":[{"n":1}]}`}, `{"a":[{"n":1}]}`, nil},
		{"null", Result{Text: "null"}, "null", nil},
		{"text", Result{Text: "first\nsecond"}, `"first\nsecond"`, nil},
		{"usage", Result{IsError: true, Text: `{"code":"usage","message":"bad","hint":"try again","reason":"target"}`}, "",
			&ErrorDoc{Code: "usage", Message: "bad", Hint: "try again", Reason: "target"}},
		{"other code", Result{IsError: true, Text: `{"code":"missing","message":"gone","reason":"gone"}`}, "",
			&ErrorDoc{Code: "operational", Message: "gone", Reason: "gone"}},
		{"empty message", Result{IsError: true, Text: `{"message":"","hint":["ignored"],"code":{"other":true}}`}, "",
			&ErrorDoc{Code: "operational"}},
		{"plain error", Result{IsError: true, Text: "exit 1: boom"}, "",
			&ErrorDoc{Code: "operational", Message: "exit 1: boom"}},
		{"non-string message", Result{IsError: true, Text: `{"code":"usage","message":null}`}, "",
			&ErrorDoc{Code: "operational", Message: `{"code":"usage","message":null}`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ok, result, doc := tt.reply.Envelope()
			if ok != (tt.doc == nil) || string(result) != tt.result || !reflect.DeepEqual(doc, tt.doc) {
				t.Fatalf("Envelope() = %v, %s, %+v, want %v, %s, %+v", ok, result, doc, tt.doc == nil, tt.result, tt.doc)
			}
		})
	}
}
