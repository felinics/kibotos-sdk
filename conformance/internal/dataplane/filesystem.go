package dataplane

import (
	"context"
	"time"

	ctrlv1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/rpc/kibotos/ctrl/v1"
	"github.com/felinics/kibotos-sdk/conformance/internal/gen/rpc/kibotos/ctrl/v1/ctrlv1connect"
	"github.com/felinics/kibotos-sdk/conformance/internal/guest"
)

// filesystem is the FilesystemService.
type filesystem struct{}

func filesOf(ctx context.Context) *guest.Files { return of(ctx).session.Guest.Files }

func (filesystem) Stat(ctx context.Context, request *ctrlv1.StatRequest) (*ctrlv1.StatResponse, error) {
	entry, err := filesOf(ctx).Stat(request.GetPath(), request.GetUser())
	if err != nil {
		return nil, err
	}
	return &ctrlv1.StatResponse{Entry: entry}, nil
}

func (filesystem) ListDir(ctx context.Context, request *ctrlv1.ListDirRequest) (*ctrlv1.ListDirResponse, error) {
	entries, err := filesOf(ctx).List(request.GetPath(), request.GetUser(), request.GetDepth())
	if err != nil {
		return nil, err
	}
	return &ctrlv1.ListDirResponse{Entries: entries}, nil
}

func (filesystem) MakeDir(ctx context.Context, request *ctrlv1.MakeDirRequest) (*ctrlv1.MakeDirResponse, error) {
	entry, err := filesOf(ctx).MakeDir(request.GetPath(), request.GetUser(), request.GetMode())
	if err != nil {
		return nil, err
	}
	return &ctrlv1.MakeDirResponse{Entry: entry}, nil
}

func (filesystem) Move(ctx context.Context, request *ctrlv1.MoveRequest) (*ctrlv1.MoveResponse, error) {
	entry, err := filesOf(ctx).Move(request.GetSource(), request.GetDestination(), request.GetUser())
	if err != nil {
		return nil, err
	}
	return &ctrlv1.MoveResponse{Entry: entry}, nil
}

func (filesystem) Remove(ctx context.Context, request *ctrlv1.RemoveRequest) (*ctrlv1.RemoveResponse, error) {
	if err := filesOf(ctx).Remove(request.GetPath(), request.GetUser()); err != nil {
		return nil, err
	}
	return &ctrlv1.RemoveResponse{}, nil
}

func (filesystem) WatchDir(ctx context.Context, request *ctrlv1.WatchDirRequest, stream ctrlv1connect.FilesystemServiceWatchDirServerStream) error {
	watcher, err := filesOf(ctx).Watch(request.GetPath(), request.GetUser(), request.GetIncludeEntry())
	if err != nil {
		return err
	}
	defer watcher.Close()
	if err := stream.Send(&ctrlv1.WatchDirResponse{Event: &ctrlv1.WatchDirResponse_Started{Started: &ctrlv1.WatchDirStartedEvent{}}}); err != nil {
		return err
	}
	for {
		var response ctrlv1.WatchDirResponse
		select {
		case event, open := <-watcher.Events:
			if !open {
				return watcher.Err()
			}
			response.Event = &ctrlv1.WatchDirResponse_Filesystem{Filesystem: event}
		case <-time.After(of(ctx).server.control.Settings().Heartbeat()):
			response.Event = &ctrlv1.WatchDirResponse_Heartbeat{Heartbeat: &ctrlv1.WatchDirHeartbeatEvent{}}
		case <-ctx.Done():
			return ctx.Err()
		}
		if err := stream.Send(&response); err != nil {
			return err
		}
	}
}
