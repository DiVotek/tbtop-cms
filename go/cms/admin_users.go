package cms

import (
	"context"
	"strconv"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/str"
)

/* Settings → Users: the host's users with their cms access, a create modal (the
user gets access at once), an edit modal (name, email, a new password) and grant
/ revoke.

Other admins' accounts belong to the admin manager: the owner, plus, while
Config.Roles is on, whoever the panel grants AbilityAdmins. Any admin edits
their own row and rows without access (and grants those access). The owner is
never revoked, and edited only by the owner. Every rule is checked on the
server: the row id comes from the client. */

// AbilityAdmins lets its holders edit and revoke other admins on the Users
// page, as the owner does. Read only while Config.Roles is on, and not in
// Abilities: a host granting a "full editor" every section does not hand out
// control of other admins by accident.
const AbilityAdmins = "tbtop-cms.admins"

const usersTable = "users"

// minPasswordBytes is UserForm's minimum (bytes).
const minPasswordBytes = 8

func (c *CMS) usersPage() *admin.Page {
	return &admin.Page{
		Path: "cms/users", Name: "cms.users", Title: "Users", TitleFn: trFn("users.title"), SubtitleFn: trFn("users.subtitle"),
		Nav: &admin.NavEntry{Label: "Users", LabelFn: navFn("nav.items.users"), Group: "System", Icon: "users", Order: 10},
		HeaderActions: func(s *admin.S, ctx *admin.PageCtx) []admin.Node {
			return []admin.Node{c.userCreateAction(s, ctx.Ctx)}
		},
		View: c.usersView,
	}
}

// userAccess is what the users table knows of every admin.
type userAccess struct {
	owners, granted map[string]bool
	self            string
	manages         bool
}

func (c *CMS) loadUserAccess(ctx *admin.Ctx) (userAccess, error) {
	a := userAccess{owners: map[string]bool{}, granted: map[string]bool{}, self: auth.ID(ctx)}
	rows, err := db.Table(tableProfiles).Select("user_id", "is_owner", "locale").Get[profileRow](ctx)
	if err != nil {
		return a, err
	}
	for _, p := range rows {
		a.granted[p.UserID] = true
		a.owners[p.UserID] = a.owners[p.UserID] || p.IsOwner
	}
	a.manages, err = c.managesAdmins(ctx)

	return a, err
}

// managesAdmins: the owner, and while Config.Roles is on AbilityAdmins.
func (c *CMS) managesAdmins(ctx *admin.Ctx) (bool, error) {
	self := auth.ID(ctx)
	if self == "" {
		return false, nil
	}
	p, err := c.store.adminProfile(ctx, self)
	if err != nil {
		return false, err
	}
	if p != nil && p.IsOwner {
		return true, nil
	}

	return c.cfg.Roles && allows(ctx, AbilityAdmins), nil
}

func (c *CMS) usersView(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
	access, err := c.loadUserAccess(ctx.Ctx)
	if err != nil {
		return nil, err
	}
	t := func(key string) string { return tr(ctx.Ctx, inSection("users", key)) }
	id := func(row admin.Row) string { return admin.ToString(row["id"]) }
	table := s.Table(usersTable).
		Source(admin.TableSource{Table: c.cfg.UsersTable}).
		Query(func(*admin.Ctx) (any, error) { return db.Table(c.cfg.UsersTable), nil }).
		Columns(
			admin.Col("name").Label(t("fields.name")).Searchable().Sortable(),
			admin.Col("email").Label(t("fields.email")).Searchable().Sortable(),
			// The row actions compare against these labels.
			admin.Col("has_access").Label(t("columns.access")).Computed().
				FormatUsing(func(_ any, row admin.Row) any {
					switch {
					// The host decides, so an admin cannot be told from a
					// stranger; the owner's row keeps its Edit hidden from others.
					case c.accessManaged():
						return t("access.managed")
					case access.owners[id(row)]:
						return t("access.owner")
					case access.granted[id(row)]:
						return t("access.granted")
					}

					return t("access.none")
				}).
				Badge(admin.Badges{
					t("access.granted"): {Color: admin.ColorInfo},
					t("access.owner"):   {Color: admin.ColorSuccess},
					t("access.none"):    {Color: admin.ColorGray},
					t("access.managed"): {Color: admin.ColorGray},
				}),
			// Off by default: projected so the row actions can be hidden per row.
			admin.Col("is_self").Label("is_self").Computed().Toggleable(true, true).
				FormatUsing(func(_ any, row admin.Row) any { return access.self != "" && id(row) == access.self }),
			admin.Col("is_owner").Label("is_owner").Computed().Toggleable(true, true).
				FormatUsing(func(_ any, row admin.Row) any { return access.owners[id(row)] }),
			admin.Col("manages_admins").Label("manages_admins").Computed().Toggleable(true, true).
				FormatUsing(func(any, admin.Row) any { return access.manages }),
		).
		Searchable("name", "email").
		DefaultSort("name", admin.Asc).
		EmptyState(t("empty.title"), t("empty.description")).
		RowActions(c.userGrantAction(s, ctx.Ctx), c.userRevokeAction(s, ctx.Ctx), c.userEditAction(s, ctx.Ctx))

	return s.Stack(table), nil
}

// userRefusal is a rule the actor broke: its message under users.
type userRefusal string

func (r userRefusal) Error() string { return string(r) }

// rowUserID is the clicked row's id in the users' key shape: an integer key
// must be canonical digits, or "01" would load another user.
func (c *CMS) rowUserID(ctx *admin.ActionCtx) (string, error) {
	id := admin.ToString(ctx.Row["id"])
	if c.cfg.UserKey == "" || c.cfg.UserKey == UserKeyInt {
		n, err := strconv.ParseInt(id, 10, 64)
		if err != nil || n < 0 || strconv.FormatInt(n, 10) != id {
			return "", notFoundError(tr(ctx.Ctx, "users.port.no_user"))
		}
	}
	if id == "" {
		return "", notFoundError(tr(ctx.Ctx, "users.port.no_user"))
	}

	return id, nil
}

func (c *CMS) userRowAction(s *admin.S, name string, run func(actx *admin.ActionCtx, id string) error, done string) *admin.ActionBuilder {
	return s.Action(name).Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
		id, err := c.rowUserID(actx)
		if err != nil {
			return nil, err
		}
		if err := run(actx, id); err != nil {
			if refusal, ok := err.(userRefusal); ok {
				return admin.NewEffects().Notify(tr(actx.Ctx, "users."+string(refusal)), "error"), nil
			}

			return nil, err
		}

		return admin.NewEffects().Notify(tr(actx.Ctx, done)).RefreshTable(usersTable), nil
	}, admin.NeedRow)
}

func (c *CMS) userGrantAction(s *admin.S, ctx *admin.Ctx) *admin.ActionBuilder {
	t := func(key string) string { return tr(ctx, inSection("users", key)) }

	return c.userRowAction(s, "userGrant", c.grantFromAdmin, "users.actions.granted").
		Label(t("actions.grant")).Confirm(t("actions.grant_title"), t("actions.grant_confirm")).
		HiddenIf(admin.CondAny(
			admin.CondEq("is_self", true), admin.CondEq("has_access", t("access.managed")), admin.CondNeq("has_access", t("access.none")),
		))
}

func (c *CMS) grantFromAdmin(ctx *admin.ActionCtx, id string) error {
	if c.accessManaged() {
		return userRefusal("validation.access_managed_by_application")
	}
	if id == auth.ID(ctx) {
		return userRefusal("validation.cannot_manage_self")
	}
	if err := c.userExists(ctx, id); err != nil {
		return err
	}
	granted, _, err := c.GrantAdmin(ctx, id)
	if err == nil && !granted {
		return userRefusal("validation.already_has_access")
	}

	return err
}

func (c *CMS) userRevokeAction(s *admin.S, ctx *admin.Ctx) *admin.ActionBuilder {
	t := func(key string) string { return tr(ctx, inSection("users", key)) }

	return c.userRowAction(s, "userRevoke", c.revokeFromAdmin, "users.actions.revoked").
		Label(t("actions.revoke")).Color(admin.ColorDanger).Confirm(t("actions.revoke_title"), t("actions.revoke_confirm")).
		HiddenIf(admin.CondAny(
			admin.CondEq("is_self", true), admin.CondEq("has_access", t("access.managed")), admin.CondEq("has_access", t("access.none")),
			admin.CondEq("is_owner", true), admin.CondNeq("manages_admins", true),
		))
}

func (c *CMS) revokeFromAdmin(ctx *admin.ActionCtx, id string) error {
	if c.accessManaged() {
		return userRefusal("validation.access_managed_by_application")
	}
	if id == auth.ID(ctx) {
		return userRefusal("validation.cannot_manage_self")
	}
	p, err := c.store.adminProfile(ctx, id)
	switch {
	case err != nil:
		return err
	case p == nil:
		return userRefusal("validation.no_access")
	case p.IsOwner:
		return userRefusal("validation.cannot_revoke_owner")
	}
	manages, err := c.managesAdmins(ctx.Ctx)
	if err != nil {
		return err
	}
	if !manages {
		return userRefusal("errors.revoke_not_allowed")
	}
	_, err = c.RevokeAdmin(ctx, id)

	return err
}

// mayEditUser: one's own row; never the owner's otherwise; another admin's
// only for the admin manager.
func (c *CMS) mayEditUser(ctx *admin.ActionCtx, id string) error {
	if id == auth.ID(ctx) {
		return nil
	}
	p, err := c.store.adminProfile(ctx, id)
	if err != nil {
		return err
	}
	if p != nil && p.IsOwner {
		return userRefusal("validation.cannot_edit_owner")
	}
	// Another admin, by the rule that lets them in (Config.IsAdmin or a profile).
	target, err := c.IsAdmin(ctx, id)
	if err != nil || !target {
		return err
	}
	manages, err := c.managesAdmins(ctx.Ctx)
	if err != nil {
		return err
	}
	if !manages {
		return userRefusal("errors.not_allowed")
	}

	return nil
}

func (c *CMS) userExists(ctx *admin.ActionCtx, id string) error {
	n, err := db.Table(c.cfg.UsersTable).WhereEq("id", userKeyValue(id)).Count(ctx)
	if err == nil && n == 0 {
		return notFoundError(tr(ctx.Ctx, "users.port.no_user"))
	}

	return err
}

// userRow is a host user as the form shows it.
type userRow struct {
	Name  *string `db:"name"`
	Email *string `db:"email"`
}

func (c *CMS) loadUser(ctx context.Context, id string) (*userRow, error) {
	return firstRow[userRow](ctx, db.Table(c.cfg.UsersTable).Select("name", "email").WhereEq("id", userKeyValue(id)))
}

func userFields(s *admin.S, ctx *admin.Ctx, create bool) []admin.Node {
	t := func(key string) string { return tr(ctx, inSection("users", key)) }
	email := s.Text("email").InputMode("email").Label(t("fields.email")).Required().Rules("email")
	if create {
		return []admin.Node{
			email,
			s.Text("name").Label(t("fields.name")).HelperText(t("helpers.name_defaults_to_email")),
			s.Password("password").Label(t("fields.password")).Required(),
		}
	}

	return []admin.Node{
		s.Text("name").Label(t("fields.name")).Required(),
		email,
		s.Password("password").Label(t("fields.password")).HelperText(t("helpers.password_blank_keeps")),
	}
}

func (c *CMS) userEditAction(s *admin.S, ctx *admin.Ctx) *admin.ActionBuilder {
	t := func(key string) string { return tr(ctx, inSection("users", key)) }
	save := s.Action("userEditSave").Label(t("tbtop-admin::action.save")).Color(admin.ColorPrimary).
		Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
			id, err := c.rowUserID(actx)
			if err != nil {
				return nil, err
			}
			if err := c.mayEditUser(actx, id); err != nil {
				return haltUser(actx, err)
			}
			if err := c.updateUser(actx, id, actx.Form); err != nil {
				return haltUser(actx, err)
			}

			return admin.NewEffects().Notify(tr(actx.Ctx, "users.actions.saved")).CloseModal().RefreshTable(usersTable), nil
		}, admin.NeedRow, admin.NeedForm)
	body := s.Form("userEdit", append(userFields(s, ctx, false), ModalFooter(s, ctx, "userEditCancel", save))...)

	return RowButton(s.Action("userEdit"), "pencil", t("tbtop-admin::action.edit")).Modal(t("actions.edit_title"), body).
		Query(func(actx *admin.ActionCtx) (map[string]any, error) {
			id, err := c.rowUserID(actx)
			if err != nil {
				return nil, err
			}
			if err := c.mayEditUser(actx, id); err != nil {
				if _, refused := err.(userRefusal); refused {
					return nil, &admin.HTTPError{Status: 403, Message: tr(actx.Ctx, "users.errors.not_allowed")}
				}

				return nil, err
			}
			u, err := c.loadUser(actx, id)
			if err != nil {
				return nil, err
			}
			if u == nil {
				return nil, notFoundError(tr(actx.Ctx, "users.port.no_user"))
			}

			return map[string]any{"name": derefString(u.Name), "email": derefString(u.Email), "password": ""}, nil
		}, admin.NeedRow).
		HiddenIf(admin.CondAny(
			admin.CondAll(admin.CondEq("is_owner", true), admin.CondNeq("is_self", true)),
			admin.CondAll(admin.CondEq("has_access", t("access.granted")), admin.CondNeq("is_self", true), admin.CondNeq("manages_admins", true)),
		))
}

// haltUser keeps the modal open with a refusal; other errors fail the call.
func haltUser(ctx *admin.ActionCtx, err error) (admin.Outcome, error) {
	if refusal, ok := err.(userRefusal); ok {
		return admin.NewEffects().HaltModal(tr(ctx.Ctx, "users."+string(refusal))), nil
	}

	return nil, err
}

func (c *CMS) userCreateAction(s *admin.S, ctx *admin.Ctx) *admin.ActionBuilder {
	t := func(key string) string { return tr(ctx, inSection("users", key)) }
	create := s.Action("userCreateSave").Label(t("actions.create")).Color(admin.ColorPrimary).
		Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
			err := db.Transaction(actx, func(txCtx context.Context) error {
				id, err := c.createUser(txCtx, actx.Form)
				if err != nil {
					return err
				}
				_, _, err = c.GrantAdmin(txCtx, id)

				return err
			})
			if err != nil {
				return haltUser(actx, err)
			}

			return admin.NewEffects().Notify(t("actions.created")).CloseModal().RefreshTable(usersTable), nil
		}, admin.NeedForm)
	body := s.Form("userCreate", append(userFields(s, ctx, true), ModalFooter(s, ctx, "userCreateCancel", create))...)

	return s.Action("userCreate").Label(t("actions.new")).Icon("plus").Color(admin.ColorPrimary).
		Modal(t("actions.create_title"), body)
}

func formText(form map[string]any, key string) string {
	return strings.TrimSpace(admin.ToString(form[key]))
}

// emailTaken reports whether another user than except holds email.
func (c *CMS) emailTaken(ctx context.Context, email, except string) (bool, error) {
	q := db.Table(c.cfg.UsersTable).WhereEq("email", email)
	if except != "" {
		q = q.WhereNe("id", userKeyValue(except))
	}
	n, err := q.Count(ctx)

	return n > 0, err
}

// createUser inserts a host user (UserForm::create: the name defaults to
// the email) and logs it, the password redacted.
func (c *CMS) createUser(ctx context.Context, form map[string]any) (string, error) {
	email, name, password := formText(form, "email"), formText(form, "name"), admin.ToString(form["password"])
	if !isEmail(email) {
		return "", userRefusal("validation.email_invalid")
	}
	if taken, err := c.emailTaken(ctx, email, ""); err != nil || taken {
		if err != nil {
			return "", err
		}

		return "", userRefusal("validation.email_exists")
	}
	if len(password) < minPasswordBytes {
		return "", userRefusal("validation.password_too_short")
	}
	hashed, err := hash.Make(ctx, password)
	if err != nil {
		return "", err
	}
	if name == "" {
		name = email
	}
	at := now(ctx)
	values := db.Values{"name": name, "email": email, "password": hashed, "created_at": at, "updated_at": at}
	id, err := c.insertUser(ctx, values)
	if err != nil {
		return "", err
	}
	changes := map[string]any{"attributes": map[string]any{"name": name, "email": email, "password": redactedValue}}

	return id, auditEvent(ctx, "user", id, "created", name, changes, nil, false)
}

// insertUser adds a row to the users table, a uuid or ulid key made here.
func (c *CMS) insertUser(ctx context.Context, values db.Values) (string, error) {
	switch c.cfg.UserKey {
	case UserKeyUUID, UserKeyULID:
		id := newUserKey(c.cfg.UserKey)
		values["id"] = id

		return id, db.Table(c.cfg.UsersTable).Insert(ctx, values)
	}
	id, err := db.Table(c.cfg.UsersTable).InsertGetID(ctx, values)

	return strconv.FormatInt(id, 10), err
}

// updateUser saves the edit form (UserForm::update): a blank password keeps
// the current one; only what changed is logged.
func (c *CMS) updateUser(ctx *admin.ActionCtx, id string, form map[string]any) error {
	before, err := c.loadUser(ctx, id)
	if err != nil {
		return err
	}
	if before == nil {
		return notFoundError(tr(ctx.Ctx, "users.port.no_user"))
	}
	email, name, password := formText(form, "email"), formText(form, "name"), admin.ToString(form["password"])
	if name == "" {
		return userRefusal("validation.name_required")
	}
	if !isEmail(email) {
		return userRefusal("validation.email_invalid")
	}
	if taken, err := c.emailTaken(ctx, email, id); err != nil || taken {
		if err != nil {
			return err
		}

		return userRefusal("validation.email_taken")
	}
	values := db.Values{"name": name, "email": email, "updated_at": now(ctx)}
	if password != "" {
		if len(password) < minPasswordBytes {
			return userRefusal("validation.password_too_short")
		}
		// Their own: this session goes on, the others end.
		if id == auth.ID(ctx) {
			if err := auth.UpdatePassword(ctx.Request, password); err != nil {
				return err
			}
		} else if values["password"], err = hash.Make(ctx, password); err != nil {
			return err
		}
	}
	if _, err := db.Table(c.cfg.UsersTable).WhereEq("id", userKeyValue(id)).Update(ctx, values); err != nil {
		return err
	}

	return auditUserUpdate(ctx, id, *before, name, email, password != "")
}

func auditUserUpdate(ctx context.Context, id string, before userRow, name, email string, passwordChanged bool) error {
	attrs, old := map[string]any{}, map[string]any{}
	if derefString(before.Name) != name {
		attrs["name"], old["name"] = name, derefString(before.Name)
	}
	if derefString(before.Email) != email {
		attrs["email"], old["email"] = email, derefString(before.Email)
	}
	if passwordChanged {
		attrs["password"], old["password"] = redactedValue, redactedValue
	}
	if len(attrs) == 0 {
		return nil
	}
	event := "updated"
	if passwordChanged && len(attrs) == 1 {
		event = "password_changed"
	}
	label := name
	if label == "" {
		label = email
	}

	return auditEvent(ctx, "user", id, event, label, map[string]any{"attributes": attrs, "old": old}, nil, false)
}

// newUserKey is a new uuid or ulid key, as Laravel's HasUuids (ordered,
// version 7) and HasUlids (lowercase) make them.
func newUserKey(key UserKey) string {
	if key == UserKeyULID {
		return strings.ToLower(str.ULID())
	}

	return str.UUID7()
}
