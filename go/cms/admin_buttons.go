package cms

import (
	"slices"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

/* The admin's buttons, placed the same on every page: an edit form has Save in
a bar on top and again at the bottom right after Cancel, Delete at the bottom
left; a list's row buttons are icons. Packages and hosts build theirs with
these too. */

// EditButtons are an edit form's buttons besides Save.
type EditButtons struct {
	// Save is the Save button's label, "" for "Save".
	Save string
	// Cancel is where Cancel goes, usually the list.
	Cancel string
	// Delete is the record's delete action, nil for none.
	Delete *admin.ActionBuilder
	// Actions are the record's other actions, in the top bar: a menu when
	// there is more than one.
	Actions []*admin.ActionBuilder
	// Short leaves out the top bar: a form of a field or two inside a page.
	Short bool
}

// EditForm is a form with the standard buttons: the bar with the unsaved mark,
// the record's actions and Save, then fields, then Delete on the left and
// Cancel and Save on the right. Mod+S saves.
func EditForm(s *admin.S, ctx *admin.Ctx, name string, buttons EditButtons, fields ...admin.Node) *admin.FormBuilder {
	label := buttons.Save
	if label == "" {
		label = tr(ctx, "tbtop-admin::action.save")
	}
	save := func(name string) *admin.ActionBuilder {
		return s.Action(name).Label(label).Color(admin.ColorPrimary).Submit()
	}
	bar := []admin.Node{s.UnsavedIndicator(), s.Spacer()}
	switch len(buttons.Actions) {
	case 0:
	case 1:
		bar = append(bar, buttons.Actions[0])
	default:
		for _, action := range buttons.Actions {
			action.Link()
		}
		bar = append(bar, s.Dropdown(tr(ctx, "tbtop-admin::table.actions.label"), buttons.Actions...))
	}
	bar = append(bar, save("saveTop"))
	var footer []admin.Node
	if buttons.Delete != nil {
		footer = append(footer, buttons.Delete)
	}
	footer = append(footer, s.Spacer(),
		s.Action("cancel").Label(tr(ctx, "tbtop-admin::action.cancel")).URL(buttons.Cancel),
		save("save").Keybinding("mod+s"))
	children := slices.Clone(fields)
	if !buttons.Short {
		children = append([]admin.Node{s.Flex(bar...).Align("center").Gap(2).Wrap()}, children...)
	}

	return s.Form(name, append(children, s.Flex(footer...).Justify("end").Gap(2))...)
}

// ModalFooter is a modal form's Cancel (an action named cancel) and submit,
// on the right.
func ModalFooter(s *admin.S, ctx *admin.Ctx, cancel string, submit *admin.ActionBuilder) admin.Node {
	return s.Flex(s.Spacer(), s.CloseButton(cancel, tr(ctx, "tbtop-admin::action.cancel")), submit).Justify("end").Gap(2)
}

// RowButton makes action a list row's button: its icon alone, label in the
// tooltip. An action that asks first is RowConfirm's or RowDelete's:
// Confirm would show the blank label on its own button.
func RowButton(action *admin.ActionBuilder, icon, label string) *admin.ActionBuilder {
	return action.Label("").Link().Icon(icon).Tooltip(label)
}

// RowConfirm is a list row's button that asks first, the action name: it opens
// a dialog titled title (text below it) whose button, the action
// name+"Confirm", runs handle with the row and closes the dialog.
func RowConfirm(s *admin.S, ctx *admin.Ctx, name, icon, label, title, text string, handle admin.ActionHandler) *admin.ActionBuilder {
	return rowDialog(s, ctx, name, icon, label, title, text, admin.ColorPrimary, handle)
}

// RowDelete is RowConfirm for a delete: the trash icon, a red button.
func RowDelete(s *admin.S, ctx *admin.Ctx, name, label, title, text string, handle admin.ActionHandler) *admin.ActionBuilder {
	return rowDialog(s, ctx, name, "trash", label, title, text, admin.ColorDanger, handle)
}

func rowDialog(s *admin.S, ctx *admin.Ctx, name, icon, label, title, text string, color admin.Color, handle admin.ActionHandler) *admin.ActionBuilder {
	confirm := s.Action(name+"Confirm").Label(label).Icon(icon).Color(color).
		Handle(func(actx *admin.ActionCtx) (admin.Outcome, error) {
			out, err := handle(actx)
			if effects, ok := out.(*admin.Effects); ok && effects != nil && err == nil {
				return effects.CloseModal(), nil
			}

			return out, err
		}, admin.NeedRow)

	return RowButton(s.Action(name), icon, label).Modal(title, ModalFooter(s, ctx, name+"Cancel", confirm), text)
}
