package cms

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

/* A host's or package's own records in the audit log: it names their type
in Config.AuditTypes and logs each change with Audit, beside the cms's
entries, so Settings → Audit log shows one history of the staff's work:

	cms.Config{AuditTypes: []cms.AuditType{{
		Key: "invoice", Events: []string{"sent", "voided"},
		Label:      func(locale string) string { return t(locale, "invoice") },
		EventLabel: func(event, locale string) string { return t(locale, "events."+event) },
	}}}

	err := cms.Audit(ctx, cms.AuditEntry{
		Type: "invoice", ID: inv.ID, Event: "sent", Label: "Invoice 2026-041",
		Context: map[string]any{"to": inv.Email},
	}) */

// AuditType names a host's record type in the audit log.
type AuditType struct {
	// Key is the entries' subject type ("invoice").
	Key string
	// Events are the type's own events, offered by the log's event filter
	// after the cms's; the cms's events (created, updated, deleted, ...)
	// need no listing.
	Events []string
	// Label names the type in locale; nil shows the key.
	Label func(locale string) string
	// EventLabel names one of Events in locale; nil, or "", shows the event.
	EventLabel func(event, locale string) string
}

// AuditEntry is one change of a host's record, as [Audit] logs it.
type AuditEntry struct {
	// Type is an [AuditType]'s key, ID the record's key.
	Type string
	ID   any
	// Event is what happened: one of the cms's events or the type's own.
	Event string
	// Label names the record in the log ("Invoice 2026-041").
	Label string
	// Old and New are the changed fields' values before and after; nil
	// for none. The log lists their keys as the changed fields.
	Old, New map[string]any
	// Context is anything else worth keeping (a reason, a number).
	Context map[string]any
}

// Audit logs the entry e when a signed-in user (or the user an API token acts as)
// made the change, in ctx's transaction; a change with nobody signed in
// (a webhook, a job) logs nothing.
func Audit(ctx context.Context, e AuditEntry) error {
	changes := map[string]any{}
	if e.Old != nil {
		changes["old"] = e.Old
	}
	if e.New != nil {
		changes["attributes"] = e.New
	}

	return auditEvent(ctx, e.Type, e.ID, e.Event, e.Label, changes, e.Context, false)
}

// addAuditTypes registers the host's audit types.
func (c *CMS) addAuditTypes(cfg Config) error {
	for _, t := range cfg.AuditTypes {
		if t.Key == "" {
			return errors.New("an audit type has an empty key")
		}
		if slices.Contains(auditTypes, t.Key) || slices.ContainsFunc(c.auditTypes, func(o AuditType) bool { return o.Key == t.Key }) {
			return fmt.Errorf("audit type [%s] is registered twice", t.Key)
		}
		c.auditTypes = append(c.auditTypes, t)
	}

	return nil
}

// auditTypeKeys are the cms's subject types, then the host's.
func (c *CMS) auditTypeKeys() []string {
	out := slices.Clone(auditTypes)
	for _, t := range c.auditTypes {
		out = append(out, t.Key)
	}

	return out
}

// auditEventKeys are the cms's events, then the host's types' own.
func (c *CMS) auditEventKeys() []string {
	out := slices.Clone(auditEvents)
	for _, t := range c.auditTypes {
		for _, e := range t.Events {
			if !slices.Contains(out, e) {
				out = append(out, e)
			}
		}
	}

	return out
}

// hostAuditLabel names a host's type (group "types") or event ("events")
// in locale; "" when no host type names it.
func (c *CMS) hostAuditLabel(group, value, locale string) string {
	for _, t := range c.auditTypes {
		switch {
		case group == "types" && t.Key == value && t.Label != nil:
			return t.Label(locale)
		case group == "events" && t.EventLabel != nil && slices.Contains(t.Events, value):
			if label := t.EventLabel(value, locale); label != "" {
				return label
			}
		}
	}

	return ""
}
