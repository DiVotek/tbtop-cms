package cms

import "reflect"

// Accepts makes a block a form block: embed it with the typed request its
// form submits, cms.Accepts[ContactRequest]. A submit is validated into an R,
// saved, and handed to the block's optional Handle(sc *SubmitContext, r *R).
type Accepts[R any] struct{}

func (Accepts[R]) formSpec() *formSpec {
	return &formSpec{request: reflect.TypeFor[R]()}
}

// formBlock is a block that embeds Accepts.
type formBlock interface{ formSpec() *formSpec }

// formSpec is what the cms reads off a form block.
type formSpec struct {
	// request is the R of Accepts[R].
	request reflect.Type
}
