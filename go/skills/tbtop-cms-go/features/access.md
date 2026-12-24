<!-- Written by TestFeatures from go/internal/features and the code; do not edit. -->

# Admin access and audit

`go doc github.com/DiVotek/tbtop-cms/go/cms <name>` has the details of any name below: read it before using one.

## Admin users

Who may use the admin, from the terminal or the Users page.

- `Config.UserKey`: UserKey is the shape of the host users' primary key, which the migrations give created_by, updated_by and user_id
- `Config.UsersTable`: UsersTable is the host's users table cms:admin:* reads and writes ("users")
- `cms:admin:create`: Create a CMS admin user, or give an existing user CMS admin access
- `cms:admin:grant`: Give an existing user CMS admin access
- `cms:admin:password`: Set a new password for an existing user and sign them out everywhere
- `cms:admin:revoke`: Take CMS admin access from a user (never from the owner)
- `cms.users` admin page: Users (System → Users)
- `go doc`: `CMS.GrantAdmin()`, `CMS.IsAdmin()`, `CMS.RevokeAdmin()`

## Access decided by the host

An app with roles of its own says who is an admin.

**Off** until the host sets `Config.IsAdmin`.

- `Config.IsAdmin`: IsAdmin lets the host decide who may use the cms admin

## Section abilities

An editor sees Pages but not Settings or Users.

**Off** until the host sets `Config.Roles`.

The cms asks and the host answers: with `Config.Roles` on, a section whose ability the panel's `Abilities`
(or `Can`) does not define is closed to everyone, the owner included. Define every one in `cms.Abilities`.
The token API and the MCP tools do not ask them.

- `Config.Roles`: Roles turns on the section abilities (tbtop-cms.pages, …)

## Sign-in and profile

The admin's sign-in page and each admin's own name, language, password and notifications.

- `Config.Profile.DisablePasswordChange`: DisablePasswordChange hides the password tab, for a host that signs admins in elsewhere (SSO, passwordless)
- `cms.login` admin page: Sign in
- `cms.profile` admin page: Profile
- `go doc`: `SignIn()`

## Audit log

Who changed what and when, in the admin and through the API; the host's records can join.

- `Config.AuditRetentionDays`: AuditRetentionDays is how long cms:audit:prune keeps audit-log entries; 0 means 365
- `Config.AuditTypes`: AuditTypes are the host's own record types it writes to the audit log with Audit, after the cms's
- `Config.NoAuditPrune`: NoAuditPrune leaves cms:audit:prune off the scheduler, for a host that keeps the whole audit log or prunes it another way
- `cms:audit:prune`: Delete audit-log entries older than the configured retention
- `cms.audit` admin page: Audit log (System → Audit log)
- `cms.audit.show` admin page: Activity
- `go doc`: `Audit()`, `CMS.PruneAudit()`
