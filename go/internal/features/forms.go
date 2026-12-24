package features

var forms = Area{Key: "forms", Title: "Forms", Features: []Feature{
	{
		Name: "Form blocks", Why: "A validated form whose submissions land in the admin's inbox.",
		Handles: []string{"page:cms.submissions*", "FormHandler", "FormChecker", "FieldLabeler", "CMS.SubmissionLabels()", "LeadName()", "LeadContact()", "LeadLabel()"},
	},
	{
		Name: "Forms a template draws", Why: "A form on every page of a type (an order form), with no block for an editor to place.",
		Handles: []string{"NamedForm"},
	},
	{
		Name: "Spam honeypot", Why: "A hidden field drops bots without a captcha.",
		Handles: []string{"Config.Forms.HoneypotField"},
	},
	{
		Name: "Upload limits", Why: "Larger files than the default 16 MiB in a form.",
		Handles: []string{"Config.Forms.Limits"},
	},
	{
		Name: "Keep no submissions", Why: "A site that may not store personal data keeps no submissions; its own code takes them.", Switch: "Config.Forms.Discard",
		Handles: []string{"Config.Forms.Discard"},
	},
	{
		Name: "Retry a failed delivery", Why: "A submission whose notification failed is sent again from its page or from code.",
		Handles: []string{"CMS.RetrySubmission()", "IsRetryable()"},
	},
}}
