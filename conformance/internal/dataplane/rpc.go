package dataplane

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"connectrpc.com/connect/v2/connectproto"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/felinics/kibotos-sdk/conformance/internal/control"
	ctrlv1 "github.com/felinics/kibotos-sdk/conformance/internal/gen/rpc/kibotos/ctrl/v1"
	"github.com/felinics/kibotos-sdk/conformance/internal/gen/rpc/kibotos/ctrl/v1/ctrlv1connect"
	"github.com/felinics/kibotos-sdk/conformance/internal/guest"
)

const rpcPrefix = "/kibotos.ctrl.v1."

// scopes are the scopes of the methods that differ from their service's.
var scopes = map[string]string{
	"FilesystemService": FilesWrite, "FilesystemService/Stat": FilesRead, "FilesystemService/ListDir": FilesRead,
	"FilesystemService/WatchDir": FilesRead, "ProcessService": Processes, "DesktopService": Desktop,
}

// newRPC returns the handler of the Connect services. It fails when the
// descriptor set has a method this server does not implement.
func (s *Server) newRPC() (http.Handler, error) {
	server := connect.NewServer(s.intercept)
	ctrlv1connect.RegisterFilesystemServiceHandler(server, filesystem{})
	ctrlv1connect.RegisterProcessServiceHandler(server, processes{s})
	ctrlv1connect.RegisterDesktopServiceHandler(server, desktop{})
	missing := slices.Clone(s.contracts.Methods)
	for spec := range server.Specs() {
		name := strings.TrimPrefix(spec.Procedure, rpcPrefix)
		missing = slices.DeleteFunc(missing, func(method string) bool { return method == name })
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("contracts/dataplane/descriptor.binpb has methods the conformance server does not implement: %s; generate its code again and add them to conformance/internal/dataplane", strings.Join(missing, ", "))
	}
	mux := http.NewServeMux()
	connecthttp.Mount(mux, server, connecthttp.WithCodecs(connectproto.NewBinaryCodec(), &jsonCodec{control: s.control}))
	return mux, nil
}

type exchangeKey struct{}

// of returns the request a method was called with.
func of(ctx context.Context) *exchange { return ctx.Value(exchangeKey{}).(*exchange) }

func (s *Server) serveRPC(e *exchange) {
	answer := &capture{ResponseWriter: e.w}
	s.rpc.ServeHTTP(flusher{answer}, e.WithContext(context.WithValue(e.Context(), exchangeKey{}, e)))
	e.status = answer.status
	if e.status == 0 {
		e.status = http.StatusOK
	}
	if e.session == nil && e.fault == nil && answer.status == http.StatusUnsupportedMediaType {
		e.violate("the request is not a Connect request with a JSON or binary body")
	}
}

type flusher struct{ *capture }

func (f flusher) Flush() { _ = http.NewResponseController(f.capture).Flush() }

// intercept does for every method what is not about the method itself: the
// credential, faults, the contract, coverage and the look of a newer server.
func (s *Server) intercept(next connect.ServerFunc) connect.ServerFunc {
	return func(ctx context.Context, spec connect.Spec, inner connect.ServerStream) error {
		e := of(ctx)
		stream := &rpcStream{ServerStream: inner, exchange: e, future: s.control.Settings().Future, many: spec.StreamType != connect.StreamTypeUnary}
		err := s.runRPC(ctx, e, spec, next, stream)
		if stream.sent == 0 || err != nil && !stream.many {
			s.record.Fail(e.operation)
		}
		return asConnect(err, stream.future)
	}
}

func (s *Server) runRPC(ctx context.Context, e *exchange, spec connect.Spec, next connect.ServerFunc, stream *rpcStream) error {
	if e.fault.Before() {
		return injected(e.fault)
	}
	scope := scopes[e.operation]
	if scope == "" {
		service, _, _ := strings.Cut(e.operation, "/")
		scope = scopes[service]
	}
	if err := s.authorize(e, scope); err != nil {
		return err
	}
	// A session that is revoked ends its calls.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(e.session.revoked, cancel)()
	err := next(ctx, spec, stream)
	var failure *guest.Failure
	if errors.As(err, &failure) && failure.Limit {
		e.violate("limit of the platform: " + failure.Message)
	}
	if e.session.over() && err != nil {
		return revoked()
	}
	return err
}

// asConnect turns the errors of this server into those of Connect.
func asConnect(err error, future bool) error {
	var failure *guest.Failure
	switch {
	case err == nil:
		return nil
	case errors.As(err, &failure):
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, "the deadline has passed")
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, "the call was canceled")
	default:
		return err
	}
	detail := &ctrlv1.ErrorDetail{
		Reason: failure.Reason, Stage: failure.Stage, Retryable: failure.Retryable, Message: failure.Message,
		AcceptedBytes: failure.AcceptedBytes, InputOffset: failure.InputOffset,
	}
	if future {
		addUnknown(detail.ProtoReflect())
	}
	result := connect.NewError(failure.Code, failure.Message)
	if encoded, err := connectproto.NewErrorDetail(detail); err == nil {
		result = result.WithDetail(encoded)
	}
	return result
}

// rpcStream checks what a call receives and shapes what it sends.
type rpcStream struct {
	connect.ServerStream
	exchange *exchange
	future   bool
	many     bool // the method answers with a stream
	sent     int
}

func (r *rpcStream) Receive(message any) error {
	err := r.ServerStream.Receive(message)
	if err == nil {
		if path := unknownField(message.(proto.Message).ProtoReflect(), ""); path != "" {
			err = fmt.Errorf("the request has a field the contract does not have, in %s", path)
		}
	} else if errors.Is(err, control.ErrBroken) {
		r.exchange.server.record.Fail(r.exchange.operation)
		control.Drop()
	} else if errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) || connect.CodeOf(err) != connect.CodeInvalidArgument {
		return err
	}
	if err != nil {
		r.exchange.violate(err.Error())
		return badRequest(err.Error())
	}
	return nil
}

func (r *rpcStream) Send(message any) error {
	fault := r.exchange.fault
	if fault != nil && fault.After { // the call had its effect, the client does not learn it
		if fault.Disconnect {
			control.Drop()
		}
		return injected(fault)
	}
	if fault != nil && fault.BreakAfterMessages != nil && r.sent >= *fault.BreakAfterMessages {
		control.Abort(r.exchange.w)
	}
	if r.future {
		message = fromTheFuture(message.(proto.Message))
	}
	if err := r.ServerStream.Send(message); err != nil {
		return err
	}
	if r.sent++; r.sent > 1 {
		return nil
	}
	r.exchange.server.record.Hit(r.exchange.operation)
	if r.future && r.many { // an event the client does not know
		event := message.(proto.Message).ProtoReflect().New()
		addUnknown(event)
		return r.ServerStream.Send(event.Interface())
	}
	return nil
}

// unknownField returns where a message has a field that is not in the
// contract, or nothing.
func unknownField(message protoreflect.Message, path string) string {
	path += string(message.Descriptor().Name())
	if len(message.GetUnknown()) > 0 {
		return path
	}
	found := ""
	eachMessage(message, func(child protoreflect.Message) {
		if found == "" {
			found = unknownField(child, path+".")
		}
	})
	return found
}

// eachMessage visits the messages directly inside a message.
func eachMessage(message protoreflect.Message, visit func(protoreflect.Message)) {
	message.Range(func(field protoreflect.FieldDescriptor, value protoreflect.Value) bool {
		switch {
		case field.IsMap() || field.Message() == nil:
		case field.IsList():
			for i := range value.List().Len() {
				visit(value.List().Get(i).Message())
			}
		default:
			visit(value.Message())
		}
		return true
	})
}

// futureEnum is an enum value, and also a field number, that no contract has.
const futureEnum = 2047

// addUnknown gives a message and everything in it a field nobody knows.
func addUnknown(message protoreflect.Message) {
	unknown := protowire.AppendTag(nil, futureEnum, protowire.BytesType)
	message.SetUnknown(append(message.GetUnknown(), protowire.AppendString(unknown, control.FutureValue)...))
	eachMessage(message, addUnknown)
}

// fromTheFuture returns the message as a newer server might send it.
func fromTheFuture(message proto.Message) proto.Message {
	changed := proto.Clone(message)
	setFutureEnums(changed.ProtoReflect())
	addUnknown(changed.ProtoReflect())
	return changed
}

// setFutureEnums replaces the values that stand for "something else": a caller
// has to treat an unknown value like them.
func setFutureEnums(message protoreflect.Message) {
	switch message := message.Interface().(type) {
	case *ctrlv1.ProcessExitedEvent:
		if message.TerminationReason == ctrlv1.ProcessTerminationReason_PROCESS_TERMINATION_REASON_SIGNALED {
			message.TerminationReason = futureEnum
		}
	case *ctrlv1.EntryInfo:
		if message.Type == ctrlv1.EntryType_ENTRY_TYPE_OTHER {
			message.Type = futureEnum
		}
	case *ctrlv1.FilesystemEvent:
		if message.Type == ctrlv1.FilesystemEventType_FILESYSTEM_EVENT_TYPE_CHMOD {
			message.Type = futureEnum
		}
	}
	eachMessage(message, setFutureEnums)
}

// jsonCodec is strict about requests: a field the contract does not have is an
// error. Its answers can carry fields and enum names of a newer server.
type jsonCodec struct{ control *control.Control }

func (*jsonCodec) Name() string   { return connect.CodecNameJSON }
func (*jsonCodec) IsBinary() bool { return false }

func (*jsonCodec) UnmarshalRead(_ context.Context, source io.Reader, message any) error {
	data, err := io.ReadAll(source)
	if err != nil {
		return err
	}
	return protojson.Unmarshal(data, message.(proto.Message))
}

func (c *jsonCodec) MarshalWrite(_ context.Context, target io.Writer, message any) error {
	data, err := protojson.Marshal(message.(proto.Message))
	if err != nil {
		return err
	}
	if c.control.Settings().Future {
		var value any
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.UseNumber()
		if err := decoder.Decode(&value); err != nil {
			return err
		}
		if data, err = json.Marshal(futureJSON(value)); err != nil {
			return err
		}
	}
	_, err = target.Write(data)
	return err
}

// futureJSON adds an unknown field to every object and gives the enum value
// nobody knows a name, as a newer server would send it.
func futureJSON(value any) any {
	switch value := value.(type) {
	case map[string]any:
		for key, field := range value {
			if number, ok := field.(json.Number); ok && number == "2047" && (key == "type" || key == "terminationReason") {
				value[key] = "VALUE_FROM_THE_FUTURE"
				continue
			}
			value[key] = futureJSON(field)
		}
		value["fieldFromTheFuture"] = control.FutureValue
	case []any:
		for i := range value {
			value[i] = futureJSON(value[i])
		}
	}
	return value
}
