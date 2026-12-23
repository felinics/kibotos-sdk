package dataplane

import (
	"context"

	ctrlv1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/rpc/kibotos/ctrl/v1"
	"github.com/felinics/kibotos-sdk/conformance/internal/guest"
)

// desktop is the DesktopService.
type desktop struct{}

func (desktop) Screenshot(ctx context.Context, _ *ctrlv1.ScreenshotRequest) (*ctrlv1.ScreenshotResponse, error) {
	image, err := of(ctx).session.Guest.Desktop.Screenshot()
	if err != nil {
		return nil, err
	}
	return &ctrlv1.ScreenshotResponse{Format: ctrlv1.ScreenshotFormat_SCREENSHOT_FORMAT_PNG, Width: guest.ScreenWidth, Height: guest.ScreenHeight, Image: image}, nil
}

func (desktop) PerformActions(ctx context.Context, request *ctrlv1.PerformActionsRequest) (*ctrlv1.PerformActionsResponse, error) {
	pointer, err := of(ctx).session.Guest.Desktop.Perform(request.GetActions())
	if err != nil {
		return nil, err
	}
	return &ctrlv1.PerformActionsResponse{Pointer: pointer}, nil
}
