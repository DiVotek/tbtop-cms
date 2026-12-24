<!-- Written by TestFeatures from go/internal/features and the code; do not edit. -->

# Forms

`go doc github.com/DiVotek/tbtop-cms/go/cms <name>` has the details of any name below: read it before using one.

## Form blocks

A validated form whose submissions land in the admin's inbox.

- `cms.submissions` admin page: Form submissions (Form submissions)
- `cms.submissions.show` admin page: Submission
- `go doc`: `CMS.SubmissionLabels()`, `FieldLabeler`, `FormChecker`, `FormHandler`, `LeadContact()`, `LeadLabel()`, `LeadName()`

## Forms a template draws

A form on every page of a type (an order form), with no block for an editor to place.

- `go doc`: `NamedForm`

## Spam honeypot

A hidden field drops bots without a captcha.

- `Config.Forms.HoneypotField`: HoneypotField is a hidden field bots fill and people do not; "" turns it off

## Upload limits

Larger files than the default 16 MiB in a form.

- `Config.Forms.Limits`: Limits are the submit route's request body limits, as laravel-go's Route.Limits takes them

## Keep no submissions

A site that may not store personal data keeps no submissions; its own code takes them.

**Off** until the host sets `Config.Forms.Discard`.

The cms then neither stores a submission nor sends a notification of it, so without the host's own code it
is lost while the visitor reads that it was sent. Give every form block a `Handle` (`FormHandler`) that
passes the submission on.

- `Config.Forms.Discard`: Discard keeps no submissions

## Retry a failed delivery

A submission whose notification failed is sent again from its page or from code.

- `go doc`: `CMS.RetrySubmission()`, `IsRetryable()`
