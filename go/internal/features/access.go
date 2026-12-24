package features

var access = Area{Title: "Admin access and audit", Features: []Feature{
	{
		Name: "Admin users", Why: "Who may use the admin, from the terminal or the Users page.",
		File:    "access.go",
		Handles: []string{"page:cms.users", "cms:admin:*", "CMS.IsAdmin()", "CMS.GrantAdmin()", "CMS.RevokeAdmin()", "Config.UsersTable", "Config.UserKey"},
	},
	{
		Name: "Access decided by the host", Why: "An app with roles of its own says who is an admin.", Switch: "Config.IsAdmin",
		File:    "access.go",
		Handles: []string{"Config.IsAdmin"},
	},
	{
		Name: "Section abilities", Why: "An editor sees Pages but not Settings or Users.", Switch: "Config.Roles",
		File:    "abilities.go",
		Note:    "The panel's `Abilities` must define every one of `cms.Abilities`: a missing one closes its section to all, the owner included. The token API and MCP do not ask them. Notifications ask them too, once the cms can load a user: `Config.UserByID`, or the function given to `CMS.MCP`.",
		Handles: []string{"Config.Roles", "Config.UserByID"},
	},
	{
		Name: "Sign-in and profile", Why: "The admin's sign-in page and each admin's own name, language, password and notifications.",
		File:    "signin.go",
		Handles: []string{"page:cms.login", "page:cms.profile", "SignIn()", "Config.Profile.DisablePasswordChange"},
	},
	{
		Name: "Audit log", Why: "Who changed what and when, in the admin and through the API; the host's records can join.",
		File:    "audit_host.go",
		Handles: []string{"page:cms.audit*", "Audit()", "Config.AuditTypes", "Config.AuditRetentionDays", "Config.NoAuditPrune", "cms:audit:prune", "CMS.PruneAudit()"},
	},
}}
