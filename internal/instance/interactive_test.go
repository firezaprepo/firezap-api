package instance

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestButtonsAndLists(t *testing.T) {
	m, g, _, _ := cloudManager(t)
	ctx := context.Background()
	b := ButtonsMessage{Header: "Order #1042", Text: "Confirm the delivery?", Footer: "Example Store",
		Buttons: []Button{{ID: "yes", Title: "Yes"}, {ID: "no", Title: "No"}}}
	if _, err := m.SendButtons(ctx, "x", "5511900000002", b); !errors.Is(err, ErrNotCloud) {
		t.Fatalf("Web mode must refuse buttons: %v", err)
	}
	configured(t, m)

	if _, err := m.SendButtons(ctx, "x", "5511900000002", b); err != nil {
		t.Fatal(err)
	}
	in := g.last()["interactive"].(map[string]any)
	btns := in["action"].(map[string]any)["buttons"].([]any)
	if in["type"] != "button" || in["header"].(map[string]any)["text"] != "Order #1042" || len(btns) != 2 ||
		btns[0].(map[string]any)["reply"].(map[string]any)["id"] != "yes" || in["footer"].(map[string]any)["text"] != "Example Store" {
		t.Errorf("buttons payload %v", in)
	}

	bad := []ButtonsMessage{
		{Text: "", Buttons: b.Buttons},
		{Text: "x"},
		{Text: "x", Buttons: []Button{{"a", "1"}, {"b", "2"}, {"c", "3"}, {"d", "4"}}},
		{Text: "x", Buttons: []Button{{"a", strings.Repeat("y", 21)}}},
		{Text: "x", Buttons: []Button{{"a", "1"}, {"a", "2"}}},
		{Text: "x", Header: strings.Repeat("h", 61), Buttons: b.Buttons},
	}
	for n, c := range bad {
		if _, err := m.SendButtons(ctx, "x", "5511900000002", c); !errors.Is(err, ErrInvalidInteractive) {
			t.Errorf("bad buttons %d: %v", n, err)
		}
	}

	l := ListMessage{Text: "Pick a time", Button: "See times", Sections: []ListSection{
		{Title: "Morning", Rows: []ListRow{{ID: "9", Title: "09:00"}, {ID: "10", Title: "10:00", Description: "Last one in the morning"}}},
		{Title: "Afternoon", Rows: []ListRow{{ID: "14", Title: "14:00"}}},
	}}
	if _, err := m.SendList(ctx, "x", "5511900000002", l); err != nil {
		t.Fatal(err)
	}
	in = g.last()["interactive"].(map[string]any)
	act := in["action"].(map[string]any)
	if in["type"] != "list" || act["button"] != "See times" || len(act["sections"].([]any)) != 2 {
		t.Errorf("list payload %v", in)
	}
	tooMany := ListMessage{Text: "x", Button: "b", Sections: []ListSection{{Rows: make([]ListRow, 11)}}}
	for n := range tooMany.Sections[0].Rows {
		tooMany.Sections[0].Rows[n] = ListRow{ID: string(rune('a' + n)), Title: "t"}
	}
	if _, err := m.SendList(ctx, "x", "5511900000002", tooMany); !errors.Is(err, ErrInvalidInteractive) {
		t.Errorf("11 rows: %v", err)
	}
	noTitle := ListMessage{Text: "x", Button: "b", Sections: []ListSection{{Rows: []ListRow{{"a", "1", ""}}}, {Rows: []ListRow{{"b", "2", ""}}}}}
	if _, err := m.SendList(ctx, "x", "5511900000002", noTitle); !errors.Is(err, ErrInvalidInteractive) {
		t.Errorf("several sections need titles: %v", err)
	}
}

func TestTemplateManagement(t *testing.T) {
	m, g, _, _ := cloudManager(t)
	ctx := context.Background()
	configured(t, m)

	if _, err := m.Templates(ctx, "x", TemplateQuery{}); !errors.Is(err, ErrCloudConfig) {
		t.Fatalf("without wabaId: %v", err)
	}
	if _, err := m.ConfigureCloud(ctx, "x", CloudSetup{WabaID: "999999"}); err != nil {
		t.Fatal(err)
	}

	list, err := m.Templates(ctx, "x", TemplateQuery{Status: "approved"})
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Templates) != 1 || list.Next != "QVFIUjZA" {
		t.Fatalf("list %+v", list)
	}
	tp := list.Templates[0]
	if tp.ID != "888888" || tp.Status != "APPROVED" || tp.Quality != "GREEN" || tp.RejectedReason != "" || len(tp.Components) == 0 {
		t.Errorf("template %+v", tp)
	}
	if !strings.Contains(g.calls[0], "status=APPROVED") || !strings.Contains(g.calls[0], "limit=100") {
		t.Errorf("query %s", g.calls[0])
	}
	if _, err := m.Templates(ctx, "x", TemplateQuery{After: "a b"}); !errors.Is(err, ErrInvalidTemplate) {
		t.Errorf("bad cursor: %v", err)
	}

	created, err := m.CreateTemplate(ctx, "x", NewTemplate{Name: "welcome", Language: "pt_BR", Category: "utility",
		Components: json.RawMessage(`[{"type":"BODY","text":"Welcome, {{1}}!","example":{"body_text":[["Ana"]]}}]`)})
	if err != nil || created.ID != "888889" || created.Status != "PENDING" {
		t.Fatalf("create %+v %v", created, err)
	}
	if c := g.calls[len(g.calls)-1]; !strings.Contains(c, `"category":"UTILITY"`) || !strings.Contains(c, `"name":"welcome"`) {
		t.Errorf("create body %s", c)
	}
	for _, bad := range []NewTemplate{
		{Name: "Welcome", Language: "pt_BR", Category: "UTILITY", Components: json.RawMessage(`[{}]`)},
		{Name: "welcome", Language: "pt_BR", Category: "PROMO", Components: json.RawMessage(`[{}]`)},
		{Name: "welcome", Language: "pt_BR", Category: "UTILITY"},
		{Name: "welcome", Language: "pt_BR", Category: "UTILITY", Components: json.RawMessage(`[]`)},
	} {
		if _, err := m.CreateTemplate(ctx, "x", bad); !errors.Is(err, ErrInvalidTemplate) {
			t.Errorf("bad template %+v: %v", bad, err)
		}
	}

	if err := m.EditTemplate(ctx, "x", "888888", "", json.RawMessage(`[{"type":"BODY","text":"Hello {{1}}"}]`)); err != nil {
		t.Fatal(err)
	}
	if err := m.EditTemplate(ctx, "x", "888888", "", nil); !errors.Is(err, ErrInvalidTemplate) {
		t.Errorf("an edit with nothing: %v", err)
	}
	if err := m.EditTemplate(ctx, "x", "../me", "UTILITY", nil); !errors.Is(err, ErrInvalidTemplate) {
		t.Errorf("bad id: %v", err)
	}

	if err := m.DeleteTemplate(ctx, "x", "welcome", "888889"); err != nil {
		t.Fatal(err)
	}
	if c := g.calls[len(g.calls)-1]; !strings.HasPrefix(c, "DELETE") || !strings.Contains(c, "name=welcome") || !strings.Contains(c, "hsm_id=888889") {
		t.Errorf("delete %s", c)
	}
}

func TestTemplateStatusEvent(t *testing.T) {
	m, _, _, ch := cloudManager(t)
	configured(t, m)
	nextEvent(t, ch)
	if _, err := m.ConfigureCloud(context.Background(), "x", CloudSetup{WabaID: "999999"}); err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"object":"whatsapp_business_account","entry":[{"id":"999999","changes":[{"field":"message_template_status_update",
		"value":{"event":"REJECTED","message_template_id":888889,"message_template_name":"welcome","message_template_language":"pt_BR","reason":"INVALID_FORMAT"}}]}]}`)
	if err := m.CloudWebhook("x", body, signBody(body, "app-secret")); err != nil {
		t.Fatal(err)
	}
	ev, d := nextEvent(t, ch)
	if ev != "template.status" || d["id"] != "888889" || d["status"] != "REJECTED" || d["reason"] != "INVALID_FORMAT" || d["name"] != "welcome" {
		t.Errorf("event %s %v", ev, d)
	}
}
