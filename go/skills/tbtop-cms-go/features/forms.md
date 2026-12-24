<!-- Written by TestFeatures from go/internal/features and the code; do not edit. -->

# Forms

`go doc github.com/DiVotek/tbtop-cms/go/cms <name>` has the details of a `Config` field's type, an interface or a function.

## Form blocks

A validated form whose submissions land in the admin's inbox.

- `CMS.SubmissionLabels()`: SubmissionLabels are the submitted fields' labels in locale from the block that took the submission; empty when the page or the block is gone
- `FieldLabeler`: FieldLabeler names a form's fields in locale (ctx carries the translations) for the inbox and the notifications, in the order they are shown
- `FormChecker`: FormChecker is a form block's own checks of a submission, from its stored values in the submit locale, after R passed its rules
- `FormHandler`: FormHandler is a form block's own handling of a valid submission, in place of the default SubmitContext.Save
- `LeadContact()`: LeadContact is how to reach the lead
- `LeadLabel()`: LeadLabel is who sent a submission
- `LeadName()`: LeadName is the name field of a submission's payload
- `cms.submissions` admin page: Form submissions (Form submissions)
- `cms.submissions.show` admin page: Submission

## Forms a template draws

A form on every page of a type (an order form), with no block for an editor to place.

- `NamedForm`: NamedForm is a form block that posts from any live page, not only where an editor placed it

## Spam honeypot

A hidden field drops bots without a captcha.

- `Config.Forms.HoneypotField`: HoneypotField is a hidden field bots fill and people do not; "" turns it off

## Upload limits

Larger files than the default 16 MiB in a form.

- `Config.Forms.Limits`: Limits are the submit route's request body limits, as laravel-go's Route.Limits takes them

## Keep no submissions

A site that may not store personal data hands submissions on and keeps nothing.

**Off** until the host sets `Config.Forms.Discard`.

- `Config.Forms.Discard`: Discard keeps no submissions

## Retry a failed delivery

A submission whose notification failed is sent again from its page or from code.

- `CMS.RetrySubmission()`: RetrySubmission runs both sides again
- `IsRetryable()`: IsRetryable is whether a retry would take the row at the time at
