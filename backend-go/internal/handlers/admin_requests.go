package handlers

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"

	"certiflow/backend/internal/auth"
	"certiflow/backend/internal/generator"
	"certiflow/backend/internal/httpapi"
	"certiflow/backend/internal/store"
)

func (d *Deps) adminRequestRoutes(r chi.Router) {
	r.Get("/requests", d.listAllRequests)
	r.Post("/requests/{id}/trigger", d.triggerRequest)
	r.Post("/requests/{id}/issue", d.issueRequest)
	r.Post("/requests/{id}/pickup", d.pickupRequest)
	r.Delete("/requests/{id}", d.deleteRequest)
}

func (d *Deps) listAllRequests(w http.ResponseWriter, r *http.Request) {
	list, err := d.Store.ListRequestsWithEmployee(r.Context())
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, list)
}

// loadRequest fetches {id} or writes the 404/500 itself.
func (d *Deps) loadRequest(w http.ResponseWriter, r *http.Request) (*store.DocumentRequest, bool) {
	req, err := d.Store.GetRequest(r.Context(), chi.URLParam(r, "id"))
	if errors.Is(err, store.ErrNotFound) {
		httpapi.Error(w, http.StatusNotFound, "Request not found")
		return nil, false
	}
	if err != nil {
		d.dbError(w, r, err)
		return nil, false
	}
	return req, true
}

// triggerRequest (re)generates synchronously, e.g. to retry a failed generation or reprint.
func (d *Deps) triggerRequest(w http.ResponseWriter, r *http.Request) {
	req, ok := d.loadRequest(w, r)
	if !ok {
		return
	}
	if err := d.Generator.Generate(r.Context(), req.ID); err != nil {
		d.internal(w, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]string{"message": "Document triggered successfully"})
}

func (d *Deps) issueRequest(w http.ResponseWriter, r *http.Request) {
	d.transition(w, r, store.StatusPending, store.StatusWaitingForPickup,
		"Cannot issue a request in %s status", "Document marked as issued — waiting for pickup", "REQUEST_ISSUED")
}

func (d *Deps) pickupRequest(w http.ResponseWriter, r *http.Request) {
	d.transition(w, r, store.StatusWaitingForPickup, store.StatusDone,
		"Cannot confirm pickup for a request in %s status", "Pickup confirmed", "REQUEST_PICKED_UP")
}

func (d *Deps) transition(w http.ResponseWriter, r *http.Request, from, to, badStatusFmt, okMsg, action string) {
	req, ok := d.loadRequest(w, r)
	if !ok {
		return
	}
	if req.Status != from {
		httpapi.Error(w, http.StatusBadRequest, fmt.Sprintf(badStatusFmt, req.Status))
		return
	}
	ctx := r.Context()
	updated, err := d.Store.TransitionRequestStatus(ctx, req.ID, from, to)
	if errors.Is(err, store.ErrNotFound) {
		httpapi.Error(w, http.StatusConflict, "Request status changed; reload and try again")
		return
	}
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	c := auth.UserFrom(ctx)
	d.Audit.Log(ctx, c.UserID, c.Role, action, req.ID, map[string]string{"requestId": req.RequestID})
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"message": okMsg, "request": updated})
}

func (d *Deps) deleteRequest(w http.ResponseWriter, r *http.Request) {
	req, ok := d.loadRequest(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	if req.FileURL != nil {
		if err := d.Objects.Remove(ctx, generator.Bucket, req.ID+".pdf"); err != nil {
			d.Log.Warn("remove stored document failed", "request", req.ID, "err", err)
		}
	}
	if err := d.Store.DeleteRequest(ctx, req.ID); err != nil {
		d.dbError(w, r, err)
		return
	}
	c := auth.UserFrom(ctx)
	d.Audit.Log(ctx, c.UserID, c.Role, "REQUEST_DELETED", req.ID, nil)
	httpapi.WriteJSON(w, http.StatusOK, map[string]string{"message": "Request deleted"})
}
