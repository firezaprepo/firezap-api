package cloud

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
)

// Template is a message template of a WhatsApp Business Account, as the Graph API lists it.
type Template struct {
	ID             string          `json:"id"`
	Name           string          `json:"name"`
	Language       string          `json:"language"`
	Status         string          `json:"status"`   // APPROVED, PENDING, REJECTED, PAUSED, DISABLED…
	Category       string          `json:"category"` // MARKETING, UTILITY or AUTHENTICATION
	Components     json.RawMessage `json:"components"`
	RejectedReason string          `json:"rejected_reason"`
	QualityScore   struct {
		Score string `json:"score"` // GREEN, YELLOW, RED or UNKNOWN
	} `json:"quality_score"`
}

// TemplateQuery filters a template list.
type TemplateQuery struct {
	Name   string // filter by template name
	Status string
	Limit  int
	After  string // cursor from the previous page
}

// TemplatePage is one page of templates.
type TemplatePage struct {
	Templates []Template
	After     string // cursor of the next page; empty on the last one
}

// Templates lists the templates of a WhatsApp Business Account.
func (c *Client) Templates(ctx context.Context, a Account, wabaID string, q TemplateQuery) (TemplatePage, error) {
	v := url.Values{}
	v.Set("fields", "id,name,language,status,category,components,rejected_reason,quality_score")
	if q.Limit > 0 {
		v.Set("limit", strconv.Itoa(q.Limit))
	}
	if q.Name != "" {
		v.Set("name", q.Name)
	}
	if q.Status != "" {
		v.Set("status", q.Status)
	}
	if q.After != "" {
		v.Set("after", q.After)
	}
	var out struct {
		Data   []Template `json:"data"`
		Paging struct {
			Cursors struct {
				After string `json:"after"`
			} `json:"cursors"`
			Next string `json:"next"`
		} `json:"paging"`
	}
	if err := c.do(ctx, a, http.MethodGet, wabaID+"/message_templates?"+v.Encode(), nil, "", &out); err != nil {
		return TemplatePage{}, err
	}
	page := TemplatePage{Templates: out.Data}
	if out.Paging.Next != "" { // without "next" this is the last page, whatever the cursor says
		page.After = out.Paging.Cursors.After
	}
	return page, nil
}

// CreatedTemplate is Meta's answer to a new template: it starts PENDING review, unless Meta
// approves it at once.
type CreatedTemplate struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Category string `json:"category"`
}

// CreateTemplate submits a new template for review. body is the template as the Graph API
// documents it (name, language, category, components…).
func (c *Client) CreateTemplate(ctx context.Context, a Account, wabaID string, body map[string]any) (CreatedTemplate, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return CreatedTemplate{}, err
	}
	var out CreatedTemplate
	err = c.do(ctx, a, http.MethodPost, wabaID+"/message_templates", bytes.NewReader(raw), "application/json", &out)
	return out, err
}

// EditTemplate changes the components or the category of a template (Meta limits how often an
// approved template can be edited).
func (c *Client) EditTemplate(ctx context.Context, a Account, templateID string, body map[string]any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	return c.do(ctx, a, http.MethodPost, templateID, bytes.NewReader(raw), "application/json", nil)
}

// DeleteTemplate deletes a template by name, in every language, or only the one with
// templateID when given.
func (c *Client) DeleteTemplate(ctx context.Context, a Account, wabaID, name, templateID string) error {
	v := url.Values{}
	v.Set("name", name)
	if templateID != "" {
		v.Set("hsm_id", templateID)
	}
	return c.do(ctx, a, http.MethodDelete, wabaID+"/message_templates?"+v.Encode(), nil, "", nil)
}
