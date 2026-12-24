package features

var access = Area{Key: "access", Title: "Admin access and audit", Features: []Feature{
	{
		Name: "Admin users", Why: "Who may use the admin, from the terminal or the Users page.",
		Handles: []string{"page:cms.users", "cms:admin:*", "CMS.IsAdmin()", "CMS.GrantAdmin()", "CMS.RevokeAdmin()", "Config.UsersTable", "Config.UserKey"},
	},
	{
		Name: "Access decided by the host", Why: "An app with roles of its own says who is an admin.", Switch: "Config.IsAdmin",
		Handles: []string{"Config.IsAdmin"},
	},
	{
		Name: "Section abilities", Why: "An editor sees Pages but not Settings or Users.", Switch: "Config.Roles",
		Handles: []string{"Config.Roles"},
	},
	{
		Name: "Sign-in and profile", Why: "The admin's sign-in page and each admin's own name, language, password and notifications.",
		Handles: []string{"page:cms.login", "page:cms.profile", "SignIn()", "Config.Profile.DisablePasswordChange"},
	},
	{
		Name: "Audit log", Why: "Who changed what and when, in the admin and through the API; the host's records can join.",
		Handles: []string{"page:cms.audit*", "Audit()", "Config.AuditTypes", "Config.AuditRetentionDays", "Config.NoAuditPrune", "cms:audit:prune", "CMS.PruneAudit()"},
	},
}}
