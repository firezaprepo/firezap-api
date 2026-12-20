package instance

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
)

// maxLinkGroups bounds one link/unlink request.
const maxLinkGroups = 20

// SubGroup is a group linked to a community.
type SubGroup struct {
	JID  string `json:"jid"`
	Name string `json:"name"`
	// IsAnnouncementGroup marks the community's announcement group, created with it.
	IsAnnouncementGroup bool `json:"isAnnouncementGroup,omitempty"`
}

// LinkResult is the outcome of linking or unlinking one group.
type LinkResult struct {
	JID   string `json:"jid"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// CreateCommunity creates a community with this number as admin. WhatsApp creates its
// announcement group with it; add groups with LinkGroups or CreateGroup(community).
func (m *Manager) CreateCommunity(ctx context.Context, id, name, description string) (Group, error) {
	if err := validGroupName(name); err != nil {
		return Group{}, err
	}
	if utf8.RuneCountInString(description) > maxGroupDescription {
		return Group{}, fmt.Errorf("%w: description is too long (max %d characters)", ErrInvalidGroup, maxGroupDescription)
	}
	rt, cli, err := m.connected(id)
	if err != nil {
		return Group{}, err
	}
	var g *types.GroupInfo
	err = m.throttled(ctx, rt, 1, func() error {
		g, err = cli.CreateGroup(ctx, whatsmeow.ReqCreateGroup{Name: strings.TrimSpace(name),
			GroupParent: types.GroupParent{IsParent: true}})
		if err != nil || strings.TrimSpace(description) == "" {
			return err
		}
		// The community exists even if the description fails: report it, do not hide the group.
		if derr := cli.SetGroupTopic(ctx, g.JID, "", "", description); derr != nil {
			m.log.Warn("community created, description not set", "instance", id, "error", derr)
		} else {
			g.Topic = description
		}
		return nil
	})
	if err != nil {
		return Group{}, err
	}
	return toGroup(g, false), nil
}

// CommunityGroups lists the groups linked to a community.
func (m *Manager) CommunityGroups(ctx context.Context, id, community string) ([]SubGroup, error) {
	jid, err := ParseGroupJID(community)
	if err != nil {
		return nil, err
	}
	_, cli, err := m.connected(id)
	if err != nil {
		return nil, err
	}
	subs, err := cli.GetSubGroups(ctx, jid)
	if err != nil {
		return nil, err
	}
	out := make([]SubGroup, 0, len(subs))
	for _, s := range subs {
		out = append(out, SubGroup{JID: s.JID.String(), Name: s.Name, IsAnnouncementGroup: s.IsDefaultSubGroup})
	}
	return out, nil
}

// LinkGroups adds existing groups to a community (link) or takes them out (unlink). This
// number must administer the community and the groups. The answer is per group.
func (m *Manager) LinkGroups(ctx context.Context, id, community, action string, groups []string) ([]LinkResult, error) {
	parent, err := ParseGroupJID(community)
	if err != nil {
		return nil, err
	}
	action = strings.ToLower(strings.TrimSpace(action))
	if action != "link" && action != "unlink" {
		return nil, fmt.Errorf("%w: action must be link or unlink", ErrInvalidGroup)
	}
	if len(groups) == 0 || len(groups) > maxLinkGroups {
		return nil, fmt.Errorf("%w: send 1 to %d groups", ErrInvalidGroup, maxLinkGroups)
	}
	children := make([]types.JID, 0, len(groups))
	for _, g := range groups {
		j, err := ParseGroupJID(g)
		if err != nil {
			return nil, err
		}
		children = append(children, j)
	}
	rt, cli, err := m.connected(id)
	if err != nil {
		return nil, err
	}
	out := make([]LinkResult, 0, len(children))
	err = m.throttled(ctx, rt, 1, func() error {
		for _, child := range children {
			var e error
			if action == "link" {
				e = cli.LinkGroup(ctx, parent, child)
			} else {
				e = cli.UnlinkGroup(ctx, parent, child)
			}
			r := LinkResult{JID: child.String(), OK: e == nil}
			if e != nil {
				r.Error = e.Error()
			}
			out = append(out, r)
		}
		return nil
	})
	return out, err
}
