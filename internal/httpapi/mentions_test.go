package httpapi

import (
	"encoding/json"
	"testing"
)

func TestMentionsBody(t *testing.T) {
	var b struct {
		Mentions mentionsBody `json:"mentions"`
	}
	for in, want := range map[string]mentionsBody{
		`{"mentions":"all"}`:                       {All: true},
		`{"mentions":" ALL "}`:                     {All: true},
		`{"mentions":["5511987654321","100@lid"]}`: {Numbers: []string{"5511987654321", "100@lid"}},
		`{}`:              {},
		`{"mentions":[]}`: {Numbers: []string{}},
	} {
		b.Mentions = mentionsBody{}
		if err := json.Unmarshal([]byte(in), &b); err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		if b.Mentions.All != want.All || len(b.Mentions.Numbers) != len(want.Numbers) {
			t.Errorf("%s: got %+v, want %+v", in, b.Mentions, want)
		}
	}
	for _, in := range []string{`{"mentions":"everyone"}`, `{"mentions":true}`, `{"mentions":[1,2]}`} {
		if err := json.Unmarshal([]byte(in), &b); err == nil {
			t.Errorf("%s: expected an error", in)
		}
	}
}
