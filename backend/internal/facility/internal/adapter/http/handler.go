// Package http is the HTTP side of the Facility context: the code that
// oapi-codegen generates from contracts/http/facility.openapi.yaml
// (api.gen.go), the callers that the document names (callers.gen.go), the
// operations that implement its strict interface, and the table from
// business error to problem.
package http

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/facility/internal/app"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/apitoken"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/httpserver"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/problem"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/usecase"
)

// defaultLimit is the page size when a request names none. It is the default
// of the limit parameter in the API document.
const defaultLimit = 20

// operations implements the operations of the Facility API over the use cases.
// It translates between the types of the API document and the types of the
// use cases, and nothing else.
type operations struct {
	rooms UseCases
}

// UseCases are the use cases of app that the operations call, as module.go
// hands them over: through usecase.Change, each one that changes something
// writes the line of who did what, and through usecase.Read the others
// (TPL-0035).
type UseCases struct {
	RegisterRoom func(context.Context, app.RegisterRoomInput) (app.Room, error)
	GetRoom      func(context.Context, app.GetRoomInput) (app.Room, error)
	ListRooms    func(context.Context, app.ListRoomsInput) ([]app.Room, string, error)
	RetireRoom   func(context.Context, app.RetireRoomInput) (app.Room, error)
}

var _ StrictServerInterface = (*operations)(nil)

// Document returns the API document that this package was generated from.
func Document() (*openapi3.T, error) {
	return GetSwagger()
}

// NewHandler returns the HTTP handler of the Facility API. It accepts the
// tokens of the callers that its API document names and of no other issuer,
// with the public keys of each from keys, and fails when keys has none for a
// caller, so that the API does not start (TPL-0030, TPL-0033). It fails as
// well when rooms lacks a use case.
func NewHandler(rooms UseCases, keys apitoken.PublicKeys, logger *slog.Logger) (http.Handler, error) {
	if err := usecase.Complete(rooms); err != nil {
		return nil, err
	}
	verifier, err := apitoken.Trust(audience, callers, keys)
	if err != nil {
		return nil, err
	}
	doc, err := Document()
	if err != nil {
		return nil, err
	}
	strict := NewStrictHandlerWithOptions(&operations{rooms: rooms}, nil, StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  httpserver.RequestError,
		ResponseErrorHandlerFunc: httpserver.ResponseError(logger),
	})
	return httpserver.NewHandler(doc, verifier, logger, func(mux *http.ServeMux) {
		HandlerWithOptions(strict, StdHTTPServerOptions{
			BaseRouter:       mux,
			ErrorHandlerFunc: httpserver.RequestError,
		})
	})
}

// actor returns who sends the request: the caller that its verified token
// names, as the actor of the use cases (TPL-0030). Every operation of the
// Facility API needs a token, so a request without a caller is a bug of the
// server, and answers 500.
func actor(ctx context.Context) (app.Actor, error) {
	caller, ok := apitoken.CallerFrom(ctx)
	if !ok {
		return app.Actor{}, errors.New("the request reached an operation without a verified caller")
	}
	if caller.Kind == apitoken.Process {
		return app.ProcessActor(caller.ID), nil
	}
	return app.PersonActor(caller.ID, caller.Roles), nil
}

// RegisterRoom implements the operation registerRoom.
func (h *operations) RegisterRoom(ctx context.Context, request RegisterRoomRequestObject) (RegisterRoomResponseObject, error) {
	who, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	body := request.Body
	openFrom, err := app.ParseTimeOfDay(body.OpenFrom)
	if err != nil {
		return nil, problem.Invalid("openFrom is not a time of day.", problem.InvalidParam{Pointer: "/openFrom", Detail: err.Error()})
	}
	openUntil, err := app.ParseTimeOfDay(body.OpenUntil)
	if err != nil {
		return nil, problem.Invalid("openUntil is not a time of day.", problem.InvalidParam{Pointer: "/openUntil", Detail: err.Error()})
	}
	room, err := h.rooms.RegisterRoom(ctx, app.RegisterRoomInput{
		Actor:     who,
		Name:      body.Name,
		Capacity:  body.Capacity,
		OpenFrom:  openFrom,
		OpenUntil: openUntil,
		TimeZone:  body.TimeZone,
	})
	if err != nil {
		return nil, toProblem(err)
	}
	return RegisterRoom201JSONResponse{
		Body:    roomResponse(room),
		Headers: RegisterRoom201ResponseHeaders{Location: "/rooms/" + room.ID.String()},
	}, nil
}

// GetRoom implements the operation getRoom.
func (h *operations) GetRoom(ctx context.Context, request GetRoomRequestObject) (GetRoomResponseObject, error) {
	who, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	room, err := h.rooms.GetRoom(ctx, app.GetRoomInput{Actor: who, Room: request.RoomId})
	if err != nil {
		return nil, toProblem(err)
	}
	return GetRoom200JSONResponse(roomResponse(room)), nil
}

// ListRooms implements the operation listRooms.
func (h *operations) ListRooms(ctx context.Context, request ListRoomsRequestObject) (ListRoomsResponseObject, error) {
	who, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	in := app.ListRoomsInput{Actor: who, Limit: defaultLimit}
	if request.Params.Limit != nil {
		in.Limit = *request.Params.Limit
	}
	if request.Params.Cursor != nil {
		in.Cursor = *request.Params.Cursor
	}
	rooms, next, err := h.rooms.ListRooms(ctx, in)
	if err != nil {
		return nil, toProblem(err)
	}
	page := RoomPage{Items: make([]Room, 0, len(rooms))}
	for _, room := range rooms {
		page.Items = append(page.Items, roomResponse(room))
	}
	if next != "" {
		page.NextCursor = &next
	}
	return ListRooms200JSONResponse(page), nil
}

// RetireRoom implements the operation retireRoom.
func (h *operations) RetireRoom(ctx context.Context, request RetireRoomRequestObject) (RetireRoomResponseObject, error) {
	who, err := actor(ctx)
	if err != nil {
		return nil, err
	}
	room, err := h.rooms.RetireRoom(ctx, app.RetireRoomInput{Actor: who, Room: request.RoomId})
	if err != nil {
		return nil, toProblem(err)
	}
	return RetireRoom200JSONResponse(roomResponse(room)), nil
}

// roomResponse is the room as the API document gives it. A room in use has
// no retiredAt, which the document writes as null.
func roomResponse(room app.Room) Room {
	response := Room{
		Id:        room.ID,
		Name:      room.Name,
		Capacity:  room.Capacity,
		OpenFrom:  room.OpenFrom.String(),
		OpenUntil: room.OpenUntil.String(),
		TimeZone:  room.TimeZone,
		CreatedAt: room.CreatedAt,
	}
	if room.Retired() {
		retiredAt := room.RetiredAt
		response.RetiredAt = &retiredAt
	}
	return response
}
