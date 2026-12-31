package features

var forms = Area{Title: "Forms", Features: []Feature{
	{
		Name: "Form blocks", Why: "A validated form whose submissions land in the admin's inbox.",
		File:    "formblock.go",
		Note:    "The inbox keeps no files: a request with a `*web.Upload` needs a `Handle` that stores the file on a private disk and saves its path (README, Files in a form).",
		Handles: []string{"page:cms.submissions*", "FormHandler", "FormChecker", "FieldLabeler", "CMS.SubmissionLabels()", "LeadName()", "LeadContact()", "LeadLabel()"},
	},
	{
		Name: "Forms a template draws", Why: "A form on every page of a type (an order form), with no block for an editor to place.",
		File:    "named_form.go",
		Handles: []string{"NamedForm"},
	},
	{
		Name: "Spam honeypot", Why: "A hidden field drops bots without a captcha.",
		File:    "cms.go",
		Handles: []string{"Config.Forms.HoneypotField"},
	},
	{
		Name: "Upload limits", Why: "Larger files than the default 16 MiB in a form.",
		File:    "site.go",
		Handles: []string{"Config.Forms.Limits"},
	},
	{
		Name: "Keep no submissions", Why: "A site that may not store personal data keeps no submissions; its own code takes them.", Switch: "Config.Forms.Discard",
		File:    "submissions.go",
		Note:    "Nothing is stored and nothing is sent: give every form block its own `Handle`, or submissions are lost.",
		Handles: []string{"Config.Forms.Discard"},
	},
	{
		Name: "Retry a failed delivery", Why: "A submission whose notification failed is sent again from its page or from code.",
		File:    "submission_notify.go",
		Handles: []string{"CMS.RetrySubmission()", "IsRetryable()"},
	},
}}
