package cms

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/cache"
	"go.laravel.com/config"
	"go.laravel.com/storage"

	"github.com/DiVotek/tbtop-cms/go/cms/lang"
)

/* The cms:doctor checks of the host's wiring that apply to Go: the media disk,
the notification channels' settings, the scheduler heartbeat, APP_URL and the
Shell's stored block lists. */

// checkMediaDisk writes, finds and deletes a probe file on the media disk.
func (c *CMS) checkMediaDisk(ctx context.Context, locale string) (HealthResult, error) {
	const id = "media_disk_writable"
	name := "public"
	if c.panel != nil && c.panel.Media != nil && c.panel.Media.Disk != "" {
		name = c.panel.Media.Disk
	}
	probe := "tbtop-cms-health-check/" + randomHex(10) + ".txt"
	written, cleaned, err := probeDisk(ctx, storage.Use(name), probe)
	switch {
	case err != nil:
		return result(ctx, locale, id, HealthError, "failed", "hints.failed", "disk", name, "error", err.Error()), nil
	case !written:
		return result(ctx, locale, id, HealthError, "failed", "hints.failed", "disk", name,
			"error", lang.T(ctx, locale, "health.checks.media_disk_writable.write_verified_false")), nil
	case !cleaned:
		return result(ctx, locale, id, HealthWarning, "delete_failed", "hints.delete_failed", "disk", name, "path", probe), nil
	}

	return result(ctx, locale, id, HealthOK, "ok", "", "disk", name), nil
}

func probeDisk(ctx context.Context, disk *storage.Disk, probe string) (written, cleaned bool, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	if err = disk.Put(ctx, probe, []byte("tbtop-cms health check")); err != nil {
		return false, false, err
	}
	if written, err = disk.Exists(ctx, probe); err != nil || !written {
		return written, false, err
	}
	// A delete the credential may not make is not an error: the probe stays.
	_ = disk.Delete(ctx, probe)
	left, err := disk.Exists(ctx, probe)

	return true, !left, err
}

// checkNotifications names what each enabled form-submission channel lacks,
// and the user lookup Config.Roles needs to notify only who may see a section.
func (c *CMS) checkNotifications(ctx context.Context, locale string) (HealthResult, error) {
	const id = "notifications_configured"
	settings, err := c.store.settingsMap(ctx)
	if err != nil {
		return HealthResult{}, err
	}
	staff, err := c.staffRecipients(ctx, settings)
	if err != nil {
		return HealthResult{}, err
	}
	routed, err := c.routeRecipients(ctx, FormSubmission, staff)
	if err != nil {
		return HealthResult{}, err
	}
	enabled := enabledChannels(FormSubmission, typeDefaultChannels(c.notificationTypes[FormSubmission]), settings)
	hint := func(key string) string { return lang.T(ctx, locale, "health.checks."+id+".hints."+key) }
	var problems []string
	if c.cfg.Roles && c.userByID() == nil {
		problems = append(problems, hint("roles_no_user"))
	}
	if slices.Contains(enabled, "mail") {
		if !slices.ContainsFunc(routed, func(r Recipient) bool { return r.Email != "" }) {
			problems = append(problems, hint("mail_no_recipients"))
		}
		if strings.TrimSpace(config.From(ctx).Mail.FromAddress) == "" {
			problems = append(problems, hint("mail_no_from"))
		}
	}
	if slices.Contains(enabled, "telegram") {
		if token, _ := settings["notifications.telegram.bot_token"].(string); strings.TrimSpace(token) == "" {
			problems = append(problems, hint("telegram_no_token"))
		}
		if !slices.ContainsFunc(routed, func(r Recipient) bool { return r.ChatID != "" }) {
			problems = append(problems, hint("telegram_no_chat_ids"))
		}
	}
	if len(problems) == 0 {
		return result(ctx, locale, id, HealthOK, "ok", ""), nil
	}

	return result(ctx, locale, id, HealthWarning, "warning", "hints.combined", "details", strings.Join(problems, " ")), nil
}

// checkSchedulerHeartbeat reads the beat the scheduled heartbeat writes each
// minute: missing before the first schedule:run, stale past five minutes.
func checkSchedulerHeartbeat(ctx context.Context, locale string) (HealthResult, error) {
	const id = "scheduler_heartbeat"
	raw, ok, err := cache.Get[string](ctx, heartbeatKey)
	if err != nil {
		return HealthResult{}, err
	}
	beat, perr := time.Parse(time.RFC3339, raw)
	if !ok && config.From(ctx).Cache.Store == "memory" {
		// schedule:run beats in its own process, out of sight from here.
		return result(ctx, locale, id, HealthOK, "not_shared", ""), nil
	}
	if !ok || perr != nil {
		return result(ctx, locale, id, HealthWarning, "missing", "hints.missing"), nil
	}
	if age := now(ctx).Sub(beat); age > heartbeatStale {
		return result(ctx, locale, id, HealthWarning, "stale", "hints.stale", "minutes", fmt.Sprint(int(age.Minutes()))), nil
	}

	return result(ctx, locale, id, HealthOK, "ok", ""), nil
}

// checkAppURL wants an absolute http(s) URL with a host in production, and
// warns on a local or plain-http one.
func (c *CMS) checkAppURL(ctx context.Context, locale string) (HealthResult, error) {
	const id = "app_url"
	env := string(config.From(ctx).App.Env)
	if env != "production" {
		return result(ctx, locale, id, HealthOK, "not_production", "", "environment", env), nil
	}
	raw := c.baseURL()
	if raw == "" {
		raw = strings.TrimRight(config.From(ctx).App.URL, "/")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		shown := raw
		if shown == "" {
			shown = "(empty)"
		}

		return result(ctx, locale, id, HealthError, "malformed", "hints.malformed", "url", shown), nil
	}
	if strings.Contains(u.Hostname(), "localhost") || u.Hostname() == "127.0.0.1" || u.Scheme == "http" {
		return result(ctx, locale, id, HealthWarning, "suspicious", "hints.suspicious", "url", raw), nil
	}

	return result(ctx, locale, id, HealthOK, "ok", "", "url", raw), nil
}

// checkShellBlocks names the stored shell block lists the Shell no longer
// declares: their blocks render nowhere.
func (c *CMS) checkShellBlocks(ctx context.Context, locale string) (HealthResult, error) {
	const id = "orphaned_shell_blocks"
	rows, err := c.store.layouts(ctx)
	if err != nil {
		return HealthResult{}, err
	}
	var declared []string
	for _, f := range formFields(c.layouts[ShellKey].Fields(admin.NewS(admin.NewCtx(ctx)))) {
		if f.FieldKind() == BlocksKind {
			declared = append(declared, f.FieldName())
		}
	}
	var orphaned []string
	for _, r := range rows {
		field, ok := strings.CutPrefix(r.Slot, ShellKey+".")
		if !ok || r.RawContent == nil || *r.RawContent == "null" || *r.RawContent == "[]" || slices.Contains(declared, field) {
			continue
		}
		orphaned = append(orphaned, field)
	}
	slices.Sort(orphaned)
	if len(orphaned) == 0 {
		return result(ctx, locale, id, HealthOK, "ok", ""), nil
	}

	return result(ctx, locale, id, HealthWarning, "warning", "hints.warning", "fields", strings.Join(orphaned, ", ")), nil
}
