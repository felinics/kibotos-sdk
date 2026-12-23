package dataplane

import (
	"context"

	ctrlv1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/rpc/kibotos/ctrl/v1"
	"github.com/felinics/kibotos-sdk/conformance/internal/gen/rpc/kibotos/ctrl/v1/ctrlv1connect"
	"github.com/felinics/kibotos-sdk/conformance/internal/guest"
)

// processes is the ProcessService.
type processes struct{ server *Server }

func find(ctx context.Context, id string) (*guest.Process, error) {
	return of(ctx).session.execution.Processes.Find(id)
}

func (p processes) Start(ctx context.Context, request *ctrlv1.StartRequest, stream ctrlv1connect.ProcessServiceStartServerStream) error {
	_, subscription, err := of(ctx).session.execution.Processes.Start(request)
	if err != nil {
		return err
	}
	return p.follow(ctx, subscription, processEvents{
		attached: func(event *ctrlv1.ProcessAttachedEvent) error {
			return stream.Send(&ctrlv1.StartResponse{Event: &ctrlv1.StartResponse_Attached{Attached: event}})
		},
		output: func(event *ctrlv1.ProcessOutputEvent) error {
			return stream.Send(&ctrlv1.StartResponse{Event: &ctrlv1.StartResponse_Output{Output: event}})
		},
		exited: func(event *ctrlv1.ProcessExitedEvent) error {
			return stream.Send(&ctrlv1.StartResponse{Event: &ctrlv1.StartResponse_Exited{Exited: event}})
		},
		heartbeat: func() error {
			return stream.Send(&ctrlv1.StartResponse{Event: &ctrlv1.StartResponse_Heartbeat{Heartbeat: &ctrlv1.ProcessHeartbeatEvent{}}})
		},
	})
}

func (p processes) Attach(ctx context.Context, request *ctrlv1.AttachRequest, stream ctrlv1connect.ProcessServiceAttachServerStream) error {
	process, err := find(ctx, request.GetExecId())
	if err != nil {
		return err
	}
	subscription, err := process.Attach(request.GetResumeFrom())
	if err != nil {
		return err
	}
	return p.follow(ctx, subscription, processEvents{
		attached: func(event *ctrlv1.ProcessAttachedEvent) error {
			return stream.Send(&ctrlv1.AttachResponse{Event: &ctrlv1.AttachResponse_Attached{Attached: event}})
		},
		output: func(event *ctrlv1.ProcessOutputEvent) error {
			return stream.Send(&ctrlv1.AttachResponse{Event: &ctrlv1.AttachResponse_Output{Output: event}})
		},
		exited: func(event *ctrlv1.ProcessExitedEvent) error {
			return stream.Send(&ctrlv1.AttachResponse{Event: &ctrlv1.AttachResponse_Exited{Exited: event}})
		},
		heartbeat: func() error {
			return stream.Send(&ctrlv1.AttachResponse{Event: &ctrlv1.AttachResponse_Heartbeat{Heartbeat: &ctrlv1.ProcessHeartbeatEvent{}}})
		},
	})
}

// processEvents send the events of a subscription, whose messages differ
// between Start and Attach.
type processEvents struct {
	attached  func(*ctrlv1.ProcessAttachedEvent) error
	output    func(*ctrlv1.ProcessOutputEvent) error
	exited    func(*ctrlv1.ProcessExitedEvent) error
	heartbeat func() error
}

// follow sends the events of a process until it has exited. The process goes
// on when the client leaves.
func (p processes) follow(ctx context.Context, subscription *guest.Subscription, send processEvents) error {
	defer subscription.Close()
	if err := send.attached(subscription.Attached()); err != nil {
		return err
	}
	for {
		output, exited, err := subscription.Next(ctx, p.server.control.Settings().Heartbeat())
		switch {
		case err != nil:
			return err
		case output != nil:
			err = send.output(output)
		case exited != nil:
			if of(ctx).session.over() { // the execution ended, not the process
				return revoked()
			}
			return send.exited(exited)
		default:
			err = send.heartbeat()
		}
		if err != nil {
			return err
		}
	}
}

func (processes) Lookup(ctx context.Context, request *ctrlv1.LookupRequest) (*ctrlv1.LookupResponse, error) {
	process, err := of(ctx).session.execution.Processes.Lookup(request.GetPid())
	if err != nil {
		return nil, err
	}
	return &ctrlv1.LookupResponse{ExecId: process.ID}, nil
}

func (processes) SendInput(ctx context.Context, request *ctrlv1.SendInputRequest) (*ctrlv1.SendInputResponse, error) {
	process, err := find(ctx, request.GetExecId())
	if err != nil {
		return nil, err
	}
	return process.Send(request)
}

func (processes) CloseStdin(ctx context.Context, request *ctrlv1.CloseStdinRequest) (*ctrlv1.CloseStdinResponse, error) {
	process, err := find(ctx, request.GetExecId())
	if err != nil {
		return nil, err
	}
	return &ctrlv1.CloseStdinResponse{}, process.CloseInput()
}

func (processes) SendSignal(ctx context.Context, request *ctrlv1.SendSignalRequest) (*ctrlv1.SendSignalResponse, error) {
	process, err := find(ctx, request.GetExecId())
	if err != nil {
		return nil, err
	}
	return &ctrlv1.SendSignalResponse{}, process.Signal(request.GetSignal())
}

func (processes) Resize(ctx context.Context, request *ctrlv1.ResizeRequest) (*ctrlv1.ResizeResponse, error) {
	process, err := find(ctx, request.GetExecId())
	if err != nil {
		return nil, err
	}
	return &ctrlv1.ResizeResponse{}, process.Resize(request.GetRows(), request.GetColumns())
}
