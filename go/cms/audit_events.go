package cms

import (
	"context"
	"fmt"

	"go.laravel.com/db"
)

/* Audit entries of actions that are no plain record write: lead status,
delivery retries and deletes of submissions, the 404 log's ignore and delete,
settings, the profile and admin access. PHP AuditContext::log call sites. */

// redactedValue stands in for a secret's value in the log.
var redactedValue = map[string]any{"changed": true, "is_redacted": true}

func submissionsOf(ctx context.Context, ids []int64) ([]SubmissionRow, error) {
	if len(ids) == 0 || !auditing(ctx) {
		return nil, nil
	}

	return db.Table(tableSubmissions).WhereIn("id", ids).OrderBy("id").Get[SubmissionRow](ctx)
}

// auditSubmission logs event on a submission, labelled "{kind} #{id}".
func auditSubmission(ctx context.Context, row SubmissionRow, event string, changes, context map[string]any) error {
	ctxProps := map[string]any{"page_id": row.PageID, "kind": row.Kind, "locale": row.Locale}
	for k, v := range context {
		ctxProps[k] = v
	}

	return auditEvent(ctx, "submission", row.ID, event, fmt.Sprintf("%s #%d", row.Kind, row.ID), changes, ctxProps, false)
}

// setLeadStatus moves the submissions of ids to status, logging each one
// whose status changed.
func (c *CMS) setLeadStatus(ctx context.Context, ids []int64, status LeadStatus) error {
	before, err := submissionsOf(ctx, ids)
	if err != nil {
		return err
	}
	if err := c.store.updateSubmissions(ctx, ids, db.Values{"lead_status": status}); err != nil {
		return err
	}

	return auditBatch(ctx, func(ctx context.Context) error {
		for _, row := range before {
			if row.LeadStatus == status {
				continue
			}
			changes := map[string]any{"attributes": map[string]any{"lead_status": status}, "old": map[string]any{"lead_status": row.LeadStatus}}
			if err := auditSubmission(ctx, row, "status_changed", changes, nil); err != nil {
				return err
			}
		}

		return nil
	})
}

// removeSubmissions deletes the submissions of ids, logging each.
func (c *CMS) removeSubmissions(ctx context.Context, ids []int64) (int64, error) {
	before, err := submissionsOf(ctx, ids)
	if err != nil {
		return 0, err
	}
	n, err := c.store.deleteSubmissions(ctx, ids)
	if err != nil {
		return 0, err
	}

	return n, auditBatch(ctx, func(ctx context.Context) error {
		for _, row := range before {
			if err := auditSubmission(ctx, row, "deleted", nil, nil); err != nil {
				return err
			}
		}

		return nil
	})
}

// auditRetry logs a delivery retry with the status it left.
func (c *CMS) auditRetry(ctx context.Context, id int64) error {
	row, err := c.store.submission(ctx, id)
	if err != nil || row == nil || !auditing(ctx) {
		return err
	}

	return auditSubmission(ctx, *row, "delivery_retried", nil, map[string]any{"result": row.Status})
}

func notFoundOf(ctx context.Context, ids []int64) ([]NotFoundRow, error) {
	if len(ids) == 0 || !auditing(ctx) {
		return nil, nil
	}

	return db.Table(tableNotFound).WhereIn("id", ids).OrderBy("id").Get[NotFoundRow](ctx)
}

func auditNotFound(ctx context.Context, row NotFoundRow, event string) error {
	return auditEvent(ctx, "not_found", row.ID, event, row.Path, nil, map[string]any{"path": row.Path, "locale": row.Locale}, false)
}

// ignoreNotFound flags the 404 rows of ids, logging each one whose flag changed.
func (c *CMS) ignoreNotFound(ctx context.Context, ids []int64, ignored bool) (int64, error) {
	before, err := notFoundOf(ctx, ids)
	if err != nil {
		return 0, err
	}
	n, err := c.store.setNotFoundIgnored(ctx, ids, ignored)
	if err != nil {
		return 0, err
	}
	event := map[bool]string{true: "ignored", false: "unignored"}[ignored]

	return n, auditBatch(ctx, func(ctx context.Context) error {
		for _, row := range before {
			if row.IsIgnored == ignored {
				continue
			}
			if err := auditNotFound(ctx, row, event); err != nil {
				return err
			}
		}

		return nil
	})
}

// removeNotFound deletes the 404 rows of ids, logging each.
func (c *CMS) removeNotFound(ctx context.Context, ids []int64) (int64, error) {
	before, err := notFoundOf(ctx, ids)
	if err != nil {
		return 0, err
	}
	n, err := c.store.deleteNotFound(ctx, ids)
	if err != nil {
		return 0, err
	}

	return n, auditBatch(ctx, func(ctx context.Context) error {
		for _, row := range before {
			if err := auditNotFound(ctx, row, "deleted"); err != nil {
				return err
			}
		}

		return nil
	})
}

// saveSettingsAudited writes values and forgets cleared, logging each key
// whose value changed (a secret's value redacted), in one batch.
func (c *CMS) saveSettingsAudited(ctx context.Context, values map[string]any, cleared, secrets []string) error {
	before := map[string]any{}
	if auditing(ctx) {
		rows, err := c.store.settings(ctx)
		if err != nil {
			return err
		}
		for _, r := range rows {
			before[r.Key] = decodeJSON(r.Value)
		}
	}
	if err := c.store.saveSettings(ctx, values); err != nil {
		return err
	}
	if err := c.store.forgetSettings(ctx, cleared); err != nil {
		return err
	}
	redact := func(key string, v any) any {
		if containsString(secrets, key) {
			return redactedValue
		}

		return v
	}

	return auditBatch(ctx, func(ctx context.Context) error {
		for _, key := range sortedKeys(values) {
			old, existed := before[key]
			if existed && sameValue(old, values[key]) {
				continue
			}
			changes := map[string]any{"attributes": map[string]any{"value": redact(key, values[key])}, "old": map[string]any{}}
			event := "created"
			if existed {
				event = "updated"
				changes["old"] = map[string]any{"value": redact(key, old)}
			}
			if err := auditEvent(ctx, "setting", key, event, key, changes, nil, false); err != nil {
				return err
			}
		}
		for _, key := range cleared {
			if _, existed := before[key]; !existed {
				continue
			}
			changes := map[string]any{"attributes": map[string]any{}, "old": map[string]any{"value": redactedValue}}
			if err := auditEvent(ctx, "setting", key, "deleted", key, changes, nil, false); err != nil {
				return err
			}
		}

		return nil
	})
}

// userLabel is a host user's name, else their email.
func (c *CMS) userLabel(ctx context.Context, userID string) string {
	rows, err := db.Table(c.cfg.UsersTable).WhereEq("id", userKeyValue(userID)).Limit(1).Get[struct {
		Name  *string `db:"name"`
		Email *string `db:"email"`
	}](ctx)
	if err != nil || len(rows) == 0 {
		return userID
	}
	if name := derefString(rows[0].Name); name != "" {
		return name
	}

	return derefString(rows[0].Email)
}

// auditProfileChange logs a change of the signed-in user's own profile field.
func (c *CMS) auditProfileChange(ctx context.Context, field string, old, now any) error {
	if sameValue(old, now) {
		return nil
	}
	id := auditUser(ctx)
	changes := map[string]any{"attributes": map[string]any{field: now}, "old": map[string]any{field: old}}

	return auditEvent(ctx, "user", id, "profile_updated", c.userLabel(ctx, id), changes, nil, false)
}

// auditPasswordChange logs the signed-in user's password change, redacted.
func (c *CMS) auditPasswordChange(ctx context.Context) error {
	id := auditUser(ctx)
	changes := map[string]any{"attributes": map[string]any{"password": redactedValue}, "old": map[string]any{"password": redactedValue}}

	return auditEvent(ctx, "user", id, "password_changed", c.userLabel(ctx, id), changes, nil, false)
}

// auditAccess logs a grant or revoke of userID's admin access, from the
// admin or the console (logged with nobody signed in too).
func (c *CMS) auditAccess(ctx context.Context, userID, event string, owner bool) error {
	has := event == "access_granted"
	changes := map[string]any{
		"attributes": map[string]any{"has_access": has, "is_owner": owner},
		"old":        map[string]any{"has_access": !has, "is_owner": false},
	}
	source := "console"
	if auditing(ctx) {
		source = "admin"
	}

	return auditEvent(ctx, "user", userID, event, c.userLabel(ctx, userID), changes, map[string]any{"source": source}, true)
}
