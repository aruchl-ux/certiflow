package handlers

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"

	"certiflow/backend/internal/auth"
	"certiflow/backend/internal/format"
	"certiflow/backend/internal/httpapi"
	"certiflow/backend/internal/store"
)

const (
	requestCooldown = 7 * 24 * time.Hour
	jsISOFormat     = "2006-01-02T15:04:05.000Z" // Date.prototype.toISOString
)

var (
	docTypes = []string{"salary_cert", "emp_cert", "visa_letter"} // payslip_copy, tax_50: not implemented
	docLangs = []string{"TH", "EN"}
	reasons  = []string{"financial", "visa", "education", "other"}
)

func (d *Deps) employeeRoutes(r chi.Router) {
	r.Get("/requests", d.listMyRequests)
	r.Post("/requests", d.createRequest)
	r.Get("/downloads/{requestId}", d.download)
}

func (d *Deps) listMyRequests(w http.ResponseWriter, r *http.Request) {
	c := auth.UserFrom(r.Context())
	if c.EmployeeID == nil {
		httpapi.Error(w, http.StatusForbidden, "User is not linked to an employee profile")
		return
	}
	list, err := d.Store.ListRequestsByEmployee(r.Context(), *c.EmployeeID)
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, list)
}

type createRequestBody struct {
	DocType             string            `json:"doc_type"`
	DocLang             string            `json:"doc_lang"`
	Reason              string            `json:"reason"`
	TemplateFields      map[string]string `json:"template_fields"`
	CountryPreferTravel *string           `json:"country_prefer_travel"`
	DepartureDate       *string           `json:"departure_date"`
	LastTravelDate      *string           `json:"last_travel_date"`
	ArrivalDate         *string           `json:"arrival_date"`
	OnDutyDate          *string           `json:"on_duty_date"`
}

func (d *Deps) createRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c := auth.UserFrom(ctx)
	if c.EmployeeID == nil {
		httpapi.Error(w, http.StatusForbidden, "User is not linked to an employee profile")
		return
	}
	var b createRequestBody
	if err := httpapi.DecodeJSON(r, &b); err != nil {
		invalid(w, "Invalid request data", map[string]string{"body": err.Error()})
		return
	}
	errs := map[string]string{}
	if !slices.Contains(docTypes, b.DocType) {
		errs["doc_type"] = "Invalid enum value"
	}
	if !slices.Contains(docLangs, b.DocLang) {
		errs["doc_lang"] = "Invalid enum value"
	}
	if !slices.Contains(reasons, b.Reason) {
		errs["reason"] = "Invalid enum value"
	}
	for name, v := range map[string]*string{"departure_date": b.DepartureDate, "last_travel_date": b.LastTravelDate, "arrival_date": b.ArrivalDate} {
		if deref(v) != "" && format.ParseDate(*v) == nil {
			errs[name] = "Invalid date"
		}
	}
	if len(errs) > 0 {
		invalid(w, "Invalid request data", errs)
		return
	}
	if b.DocType == "visa_letter" && (deref(b.CountryPreferTravel) == "" || deref(b.DepartureDate) == "" ||
		deref(b.LastTravelDate) == "" || deref(b.ArrivalDate) == "" || deref(b.OnDutyDate) == "") {
		httpapi.Error(w, http.StatusBadRequest, "Visa letter requires: country_prefer_travel, departure_date, last_travel_date, arrival_date, on_duty_date")
		return
	}

	empID := *c.EmployeeID
	last, err := d.Store.LatestRequestCreatedAt(ctx, empID, b.DocType, d.now().Add(-requestCooldown))
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	if last != nil {
		httpapi.WriteJSON(w, http.StatusTooManyRequests, map[string]string{
			"error": "cooldown", "next_available": last.Add(requestCooldown).UTC().Format(jsISOFormat),
		})
		return
	}

	req, err := d.Store.CreateRequest(ctx, store.NewRequest{
		DocType: b.DocType, DocLang: b.DocLang, Reason: b.Reason, EmployeeID: empID,
		TemplateFields:      b.TemplateFields,
		CountryPreferTravel: nilIfEmpty(deref(b.CountryPreferTravel)),
		DepartureDate:       format.ParseDate(deref(b.DepartureDate)),
		LastTravelDate:      format.ParseDate(deref(b.LastTravelDate)),
		ArrivalDate:         format.ParseDate(deref(b.ArrivalDate)),
		OnDutyDate:          nilIfEmpty(deref(b.OnDutyDate)),
	})
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	id := req.ID
	if !d.Jobs.Submit("docgen:"+id, func(ctx context.Context) error { return d.Generator.Generate(ctx, id) }) {
		d.Log.Warn("document generation not queued; admin can trigger it", "request", id)
	}
	httpapi.WriteJSON(w, http.StatusCreated, req)
}

func (d *Deps) download(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c := auth.UserFrom(ctx)
	req, err := d.Store.GetRequest(ctx, chi.URLParam(r, "requestId"))
	if errors.Is(err, store.ErrNotFound) {
		httpapi.Error(w, http.StatusNotFound, "Request not found")
		return
	}
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	if c.EmployeeID == nil || req.EmployeeID != *c.EmployeeID {
		httpapi.Error(w, http.StatusForbidden, "Forbidden")
		return
	}
	if req.Status == store.StatusPending || req.FileURL == nil {
		httpapi.Error(w, http.StatusNotFound, "Document not ready")
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]string{"url": *req.FileURL})
}
