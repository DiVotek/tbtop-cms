package cms

import (
	"bytes"
	"encoding/json"
	"errors"
	"html"
	"strconv"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

/* Problem blocks, PHP BlockRowProblem, ProblemBlocks and ProblemBlocksAction:
the stored rows the site skips get no tab. "Problem blocks (N)" lists them,
inactive ones included, with why, their saved data and "Delete row", which
goes through the editor's own write with the whole form. */

const (
	problemUnregistered       = "unregistered"
	problemSharedMissing      = "shared_missing"
	problemSharedKindMismatch = "shared_kind_mismatch"
)

// blockProblem is why the site cannot render row, "" when it can; shared
// are the shared blocks by id.
func (c *CMS) blockProblem(row map[string]any, shared map[int64]SharedBlockRow) string {
	if _, ok := c.blocks[rowKind(row)]; !ok {
		return problemUnregistered
	}
	ref, ok := sharedRef(row)
	if !ok {
		return ""
	}
	source, found := shared[ref]
	if !found {
		return problemSharedMissing
	}
	if source.Kind != rowKind(row) {
		return problemSharedKindMismatch
	}

	return ""
}

// problemsAction is "Problem blocks (N)", named {prefix}ProblemBlocks; nil
// when every row renders. Call it after tabs, which loads the shared blocks.
func (e *blockEditor) problemsAction(s *admin.S, ctx *admin.Ctx, prefix string) *admin.ActionBuilder {
	var rows []admin.Node
	for _, row := range blockRows(e.target.content) {
		if reason := e.c.blockProblem(row, e.shared); reason != "" {
			rows = append(rows, e.problemRow(s, ctx, prefix, row, reason))
		}
	}
	if len(rows) == 0 {
		return nil
	}

	return s.Action(prefix+"ProblemBlocks").
		Label(tr(ctx, "pages.problem_blocks.action", "count", strconv.Itoa(len(rows)))).
		Color(admin.ColorDanger).Outlined().
		Modal(tr(ctx, "pages.problem_blocks.title"), s.Stack(
			s.DisplayText(tr(ctx, "pages.problem_blocks.description")).Variant("muted"),
			s.Stack(rows...).Gap(3),
		)).
		ModalWidth(admin.Size2xl)
}

func (e *blockEditor) problemRow(s *admin.S, ctx *admin.Ctx, prefix string, row map[string]any, reason string) admin.Node {
	id := rowID(row)
	ref, _ := sharedRef(row)
	remove := s.Action(prefix+"ProblemDelete_"+id).Label(tr(ctx, "pages.problem_blocks.delete")).
		Color(admin.ColorDanger).
		Confirm(tr(ctx, "pages.problem_blocks.delete_title"), tr(ctx, "pages.problem_blocks.delete_confirm")).
		WithoutValidation(e.skipsGate()).
		Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) { return e.deleteProblemRow(actx, id) }, admin.NeedForm)
	why := tr(ctx, "pages.problem_blocks.reasons."+reason, "kind", rowKind(row), "id", strconv.FormatInt(ref, 10))

	return s.Flex(
		s.Flex(s.DisplayText(e.c.kindLabel(ctx, rowKind(row))).Variant("subheading"), s.Spacer(), remove).Align("center").Gap(2),
		s.DisplayText(why).Variant("muted"),
		s.DisplayHtml(problemDataHTML(asMap(row["data"]))).Trusted(),
	).Direction("col").Gap(2).Card()
}

// deleteProblemRow removes the row through the editor's write: a stale form
// halts the modal with the conflict message, PHP's answer.
func (e *blockEditor) deleteProblemRow(ctx *admin.ActionCtx, id string) (admin.Outcome, error) {
	content := withoutRow(e.c.applyBlocks(blockRows(e.target.content), ctx.Form), id)
	if e.target.page != nil {
		why, err := e.c.savePageForm(ctx, e.target.page, e.structuralForm(ctx.Form), content)
		if errors.Is(err, errPageConflict) {
			return admin.NewEffects().HaltModal(tr(ctx.Ctx, "pages.conflict.message")), nil
		}
		if err != nil {
			return nil, err
		}
		// The modal has none of the editor's fields: its message halts it.
		if why.refused() {
			return admin.NewEffects().HaltModal(why.message), nil
		}
	} else if err := e.c.store.saveLayout(ctx, e.target.slot, layoutContent, content); err != nil {
		return nil, err
	}

	return admin.NewEffects().CloseModal().Notify(tr(ctx.Ctx, "pages.problem_blocks.deleted")).Redirect(e.reload), nil
}

func withoutRow(content []any, id string) []any {
	out := make([]any, 0, len(content))
	for _, raw := range content {
		if rowID(asMap(raw)) != id {
			out = append(out, raw)
		}
	}

	return out
}

// problemDataHTML is the saved data as pretty JSON in an escaped <pre>: the
// admin has no code node, and trusted HTML skips the sanitizer.
func problemDataHTML(data map[string]any) string {
	if data == nil {
		data = map[string]any{}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "    ")
	_ = enc.Encode(data)
	pretty := bytes.TrimRight(buf.Bytes(), "\n")

	return `<pre data-testid="problem-block-data" style="margin:0;padding:8px 12px;max-height:16rem;overflow:auto;font-size:12px;` +
		`font-family:ui-monospace,SFMono-Regular,Menlo,monospace;white-space:pre-wrap;word-break:break-word">` +
		html.EscapeString(string(pretty)) + `</pre>`
}
