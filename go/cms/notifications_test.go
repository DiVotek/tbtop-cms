package cms

import (
	"context"
	"strings"
	"testing"
)

type orderPayload struct{ Number string }

type orderShipped struct{}

func (orderShipped) Key() string         { return "order.shipped" }
func (orderShipped) Label(string) string { return "Order shipped" }
func (orderShipped) Render(p orderPayload, _ Format, locale string) (*Rendered, error) {
	return &Rendered{Subject: "Order " + p.Number + " (" + locale + ")"}, nil
}

type untypedRender struct{ orderShipped }

func (untypedRender) Key() string { return "order.untyped" }
func (untypedRender) Render(p orderPayload, _ Format) (*Rendered, error) {
	return nil, nil
}

type noRender struct{}

func (noRender) Key() string         { return "order.none" }
func (noRender) Label(string) string { return "None" }

type pointerRender struct{}

func (pointerRender) Key() string         { return "order.pointer" }
func (pointerRender) Label(string) string { return "Pointer" }
func (*pointerRender) Render(p orderPayload, _ Format, _ string) (*Rendered, error) {
	return nil, nil
}

// A type's Render takes its own payload type, checked when the cms starts.
func TestANotificationTypeRendersItsOwnPayload(t *testing.T) {
	c, err := build(Config{NotificationTypes: []NotificationType{orderShipped{}}})
	if err != nil {
		t.Fatal(err)
	}
	r := c.notificationTypes["order.shipped"].render
	if err := r.accepts("order.shipped", orderPayload{Number: "42"}); err != nil {
		t.Fatal(err)
	}
	got, err := r.call(orderPayload{Number: "42"}, FormatShort, "uk")
	if err != nil || got.Subject != "Order 42 (uk)" {
		t.Errorf("rendered = %+v, %v", got, err)
	}

	for name, nt := range map[string]NotificationType{
		"Render is func(cms.orderPayload, cms.Format) (*cms.Rendered, error)": untypedRender{},
		"has no Render method":   noRender{},
		"has a pointer receiver": pointerRender{},
	} {
		if _, err := build(Config{NotificationTypes: []NotificationType{nt}}); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%T: err = %v, want %q", nt, err, name)
		}
	}
}

// Notify refuses a payload of another type before it sends anything.
func TestNotifyRefusesAPayloadOfAnotherType(t *testing.T) {
	c, err := build(Config{NotificationTypes: []NotificationType{orderShipped{}}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Notify(context.Background(), "order.shipped", FormSubmissionPayload{}, nil)
	if err == nil || !strings.Contains(err.Error(), "expects a payload of type [cms.orderPayload], got [cms.FormSubmissionPayload]") {
		t.Errorf("err = %v", err)
	}
	if _, err := c.Notify(context.Background(), "order.shipped", nil, nil); err == nil {
		t.Errorf("a nil payload went through")
	}
}
