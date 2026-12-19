package main

import (
	"context"
	"strings"

	"github.com/prusa3d/prusa-connect/sdk/accessapi"
)

// The host lets anyone who may open the extension call its routes, and takes
// operate on the module before a route that changes something. On top of
// that the module asks per printer: observe to see its pictures and checks,
// operate to take or remove its reference and to test it. Both are in
// permissions:, so the module may ask about them without a checks: entry.
const (
	actionObserve = "observe"
	actionOperate = "operate"
	objectDevice  = "device"
)

// checker is the part of the access client the routes need, so a test can
// stand in a fake.
type checker interface {
	Check(ctx context.Context, params accessapi.CheckParams) (accessapi.Decision, error)
}

// may reports whether person may do action on the printer device. It fails
// closed: no person, no printer, an error or a refusal all answer false.
func may(ctx context.Context, access checker, person, action, device string) bool {
	if access == nil || strings.TrimSpace(person) == "" || strings.TrimSpace(device) == "" {
		// An empty subject would ask about the module itself.
		return false
	}

	decision, err := access.Check(ctx, accessapi.CheckParams{
		Subject:    person,
		Action:     action,
		ObjectType: objectDevice,
		ObjectID:   device,
	})

	return err == nil && decision.Allowed
}

// moduleMay reports whether the module itself may do action on the printer:
// an empty subject asks about this instance. It fails closed.
func moduleMay(ctx context.Context, access checker, action, device string) bool {
	if access == nil || strings.TrimSpace(device) == "" {
		return false
	}

	decision, err := access.Check(ctx, accessapi.CheckParams{
		Action:     action,
		ObjectType: objectDevice,
		ObjectID:   device,
	})

	return err == nil && decision.Allowed
}
