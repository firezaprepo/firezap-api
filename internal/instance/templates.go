package instance

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/firezaprepo/firezap-api/internal/cloud"
)

// Template management (Cloud API mode): templates belong to the WhatsApp Business Account, so
// the instance needs its wabaId.

// TemplateInfo is a template of the account.
type TemplateInfo struct {
	ID             string          `json:"id"`
	Name           string          `json:"name"`
	Language       string          `json:"language"`
	Status         string          `json:"status"`
	Category       string          `json:"category"`
	Components     json.RawMessage `json:"components,omitempty"`
	Quality        string          `json:"quality,omitempty"`
	RejectedReason string          `json:"rejectedReason,omitempty"`
}

// TemplateList is one page of templates.
type TemplateList struct {
	Templates []TemplateInfo `json:"templates"`
	// Next is the cursor of the next page (pass it as "after"); absent on the last page.
	Next string `json:"next,omitempty"`
}

// TemplateQuery filters a template list.
type TemplateQuery struct {
	Name   string
	Status string
	Limit  int
	After  string
}

// NewTemplate is a template to submit for review.
type NewTemplate struct {
	Name                string
	Language            string
	Category            string
	Components          json.RawMessage
	AllowCategoryChange bool
}

var (
	templateStatusRe = regexp.MustCompile(`^[A-Z_]{1,30}$`)
	cursorRe         = regexp.MustCompile(`^[A-Za-z0-9_=-]{1,512}$`)
	templateCategory = map[string]bool{"MARKETING": true, "UTILITY": true, "AUTHENTICATION": true}
)

// waba returns what template management needs: the account and the WhatsApp Business Account.
func (m *Manager) waba(id string) (cloud.Account, string, *runtime, error) {
	rt, err := m.get(id)
	if err != nil {
		return cloud.Account{}, "", nil, err
	}
	acct, err := rt.account()
	if err != nil {
		return cloud.Account{}, "", nil, fmt.Errorf("%w: templates belong to instances in Cloud API mode", ErrNotCloud)
	}
	rt.mu.Lock()
	waba := ""
	if rt.cloud != nil {
		waba = rt.cloud.cfg.WabaID
	}
	rt.mu.Unlock()
	if waba == "" {
		return cloud.Account{}, "", nil, fmt.Errorf("%w: set wabaId (PUT /instances/{id}/cloud) to manage templates: they belong to the WhatsApp Business Account", ErrCloudConfig)
	}
	return acct, waba, rt, nil
}

// components checks a components array and returns its items.
func components(raw json.RawMessage, required bool) ([]json.RawMessage, error) {
	if c := strings.TrimSpace(string(raw)); c == "" || c == "null" {
		if required {
			return nil, fmt.Errorf("%w: components are required (at least the BODY)", ErrInvalidTemplate)
		}
		return nil, nil
	}
	if len(raw) > maxComponents {
		return nil, fmt.Errorf("%w: components are too large", ErrInvalidTemplate)
	}
	var list []json.RawMessage
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("%w: components must be a JSON array", ErrInvalidTemplate)
	}
	if required && len(list) == 0 {
		return nil, fmt.Errorf("%w: components are required (at least the BODY)", ErrInvalidTemplate)
	}
	return list, nil
}

func publicTemplate(t cloud.Template) TemplateInfo {
	out := TemplateInfo{ID: t.ID, Name: t.Name, Language: t.Language, Status: t.Status, Category: t.Category,
		Quality: t.QualityScore.Score, RejectedReason: t.RejectedReason}
	if r := t.RejectedReason; r == "NONE" {
		out.RejectedReason = ""
	}
	if len(t.Components) > 0 && string(t.Components) != "null" {
		out.Components = t.Components
	}
	return out
}

// Templates lists the templates of the instance's WhatsApp Business Account.
func (m *Manager) Templates(ctx context.Context, id string, q TemplateQuery) (TemplateList, error) {
	acct, waba, rt, err := m.waba(id)
	if err != nil {
		return TemplateList{}, err
	}
	q.Name, q.Status, q.After = strings.TrimSpace(q.Name), strings.ToUpper(strings.TrimSpace(q.Status)), strings.TrimSpace(q.After)
	switch {
	case q.Name != "" && !templateNameRe.MatchString(q.Name):
		return TemplateList{}, fmt.Errorf("%w: name must be lowercase letters, digits and _", ErrInvalidTemplate)
	case q.Status != "" && !templateStatusRe.MatchString(q.Status):
		return TemplateList{}, fmt.Errorf("%w: status must be like APPROVED, PENDING or REJECTED", ErrInvalidTemplate)
	case q.After != "" && !cursorRe.MatchString(q.After):
		return TemplateList{}, fmt.Errorf("%w: after must be the cursor of the previous page", ErrInvalidTemplate)
	}
	if q.Limit <= 0 || q.Limit > 100 {
		q.Limit = 100
	}
	page, err := m.cloudAPI.Templates(ctx, acct, waba, cloud.TemplateQuery(q))
	if err != nil {
		m.noteCloudError(rt, err)
		return TemplateList{}, err
	}
	out := TemplateList{Templates: make([]TemplateInfo, 0, len(page.Templates)), Next: page.After}
	for _, t := range page.Templates {
		out.Templates = append(out.Templates, publicTemplate(t))
	}
	return out, nil
}

// CreateTemplate submits a template for Meta's review. It usually starts PENDING; the result
// arrives as a template.status event (subscribe the app to message_template_status_update).
func (m *Manager) CreateTemplate(ctx context.Context, id string, t NewTemplate) (TemplateInfo, error) {
	acct, waba, rt, err := m.waba(id)
	if err != nil {
		return TemplateInfo{}, err
	}
	t.Name, t.Language = strings.TrimSpace(t.Name), strings.TrimSpace(t.Language)
	t.Category = strings.ToUpper(strings.TrimSpace(t.Category))
	switch {
	case !templateNameRe.MatchString(t.Name):
		return TemplateInfo{}, fmt.Errorf("%w: name must be lowercase letters, digits and _ (up to 512)", ErrInvalidTemplate)
	case !languageRe.MatchString(t.Language):
		return TemplateInfo{}, fmt.Errorf("%w: language must be a language code, like pt_BR or en_US", ErrInvalidTemplate)
	case !templateCategory[t.Category]:
		return TemplateInfo{}, fmt.Errorf("%w: category must be MARKETING, UTILITY or AUTHENTICATION", ErrInvalidTemplate)
	}
	list, err := components(t.Components, true)
	if err != nil {
		return TemplateInfo{}, err
	}
	body := map[string]any{"name": t.Name, "language": t.Language, "category": t.Category, "components": list}
	if t.AllowCategoryChange {
		body["allow_category_change"] = true
	}
	res, err := m.cloudAPI.CreateTemplate(ctx, acct, waba, body)
	if err != nil {
		m.noteCloudError(rt, err)
		return TemplateInfo{}, err
	}
	cat := res.Category
	if cat == "" {
		cat = t.Category
	}
	return TemplateInfo{ID: res.ID, Name: t.Name, Language: t.Language, Status: res.Status, Category: cat}, nil
}

// EditTemplate changes the components and/or the category of a template.
func (m *Manager) EditTemplate(ctx context.Context, id, templateID, category string, comps json.RawMessage) error {
	acct, _, rt, err := m.waba(id)
	if err != nil {
		return err
	}
	if !cloud.ValidID(templateID) {
		return fmt.Errorf("%w: the template id is the numeric id from the template list", ErrInvalidTemplate)
	}
	body := map[string]any{}
	if c := strings.ToUpper(strings.TrimSpace(category)); c != "" {
		if !templateCategory[c] {
			return fmt.Errorf("%w: category must be MARKETING, UTILITY or AUTHENTICATION", ErrInvalidTemplate)
		}
		body["category"] = c
	}
	list, err := components(comps, false)
	if err != nil {
		return err
	}
	if len(list) > 0 {
		body["components"] = list
	}
	if len(body) == 0 {
		return fmt.Errorf("%w: send components and/or category", ErrInvalidTemplate)
	}
	if err := m.cloudAPI.EditTemplate(ctx, acct, templateID, body); err != nil {
		m.noteCloudError(rt, err)
		return err
	}
	return nil
}

// DeleteTemplate deletes a template by name, in every language, or only the language whose
// template id is given.
func (m *Manager) DeleteTemplate(ctx context.Context, id, name, templateID string) error {
	acct, waba, rt, err := m.waba(id)
	if err != nil {
		return err
	}
	name, templateID = strings.TrimSpace(name), strings.TrimSpace(templateID)
	if !templateNameRe.MatchString(name) {
		return fmt.Errorf("%w: name must be the template name", ErrInvalidTemplate)
	}
	if templateID != "" && !cloud.ValidID(templateID) {
		return fmt.Errorf("%w: id must be the numeric template id", ErrInvalidTemplate)
	}
	if err := m.cloudAPI.DeleteTemplate(ctx, acct, waba, name, templateID); err != nil {
		m.noteCloudError(rt, err)
		return err
	}
	return nil
}

// templateStatus turns a message_template_status_update change into template.status events,
// for every instance of the same WhatsApp Business Account and app.
func (m *Manager) templateStatus(wabaID, secret string, v cloud.Value) {
	if wabaID == "" || v.Event == "" {
		return
	}
	data := map[string]any{"id": v.MessageTemplateID.String(), "name": v.MessageTemplateName,
		"language": v.MessageTemplateLanguage, "status": v.Event}
	if v.Reason != "" && v.Reason != "NONE" {
		data["reason"] = v.Reason
	}
	m.mu.RLock()
	var targets []*runtime
	for _, rt := range m.instances {
		rt.mu.Lock()
		if rt.cloud != nil && rt.cloud.cfg.WabaID == wabaID && rt.cloud.cfg.AppSecret == secret {
			targets = append(targets, rt)
		}
		rt.mu.Unlock()
	}
	m.mu.RUnlock()
	if len(targets) == 0 {
		m.log.Warn("cloud api: template update for an account no instance has as wabaId")
	}
	for _, rt := range targets {
		m.emit(rt, "template.status", data)
	}
}
