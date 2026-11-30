package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"certiflow/backend/internal/auth"
	"certiflow/backend/internal/format"
	"certiflow/backend/internal/httpapi"
	"certiflow/backend/internal/store"
)

func (d *Deps) adminServiceChargeRoutes(r chi.Router) {
	r.Get("/service-charges", d.listServiceCharges)
	r.Post("/service-charges", d.createServiceCharge)
	r.Post("/service-charges/distribute", d.distributeServiceCharges)
	r.Patch("/service-charges/{id}", d.updateServiceCharge)
	r.Delete("/service-charges/{id}", d.deleteServiceCharge)
}

func (d *Deps) listServiceCharges(w http.ResponseWriter, r *http.Request) {
	list, err := d.Store.ListServiceChargesWithEmployee(r.Context())
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, list)
}

func (d *Deps) createServiceCharge(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c := auth.UserFrom(ctx)
	var b struct {
		EmployeeID string          `json:"employee_id"`
		Month      *int            `json:"month"`
		Year       *int            `json:"year"`
		Amount     json.RawMessage `json:"amount"`
	}
	if err := httpapi.DecodeJSON(r, &b); err != nil {
		invalid(w, "Invalid payload", map[string]string{"body": err.Error()})
		return
	}
	errs := map[string]string{}
	if _, err := uuid.Parse(b.EmployeeID); err != nil {
		errs["employee_id"] = "Invalid uuid"
	}
	if b.Month == nil || *b.Month < 1 || *b.Month > 12 {
		errs["month"] = "Expected integer 1-12"
	}
	if b.Year == nil || *b.Year < 2000 || *b.Year > 2100 {
		errs["year"] = "Expected integer 2000-2100"
	}
	amount, ok := jsonNumber(b.Amount)
	if !ok {
		errs["amount"] = "Expected string or number"
	}
	if len(errs) > 0 {
		invalid(w, "Invalid payload", errs)
		return
	}
	exists, err := d.Store.ServiceChargeExists(ctx, b.EmployeeID, *b.Month, *b.Year)
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	if exists {
		httpapi.Error(w, http.StatusBadRequest, "A service charge for this employee/month/year already exists")
		return
	}
	id, err := d.Store.CreateServiceCharge(ctx, b.EmployeeID, *b.Month, *b.Year, amount)
	if store.IsForeignKeyViolation(err) {
		httpapi.Error(w, http.StatusBadRequest, "Employee not found")
		return
	}
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	sc, err := d.Store.GetServiceChargeWithEmployee(ctx, id)
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	d.Audit.Log(ctx, c.UserID, c.Role, "SERVICE_CHARGE_CREATED", id, map[string]any{
		"employee_id": b.EmployeeID, "month": *b.Month, "year": *b.Year, "amount": amount,
	})
	httpapi.WriteJSON(w, http.StatusCreated, sc)
}

func (d *Deps) updateServiceCharge(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c := auth.UserFrom(ctx)
	var b struct {
		Amount json.RawMessage `json:"amount"`
	}
	_ = httpapi.DecodeJSON(r, &b)
	amount, ok := jsonNumber(b.Amount)
	if !ok || amount < 0 {
		httpapi.Error(w, http.StatusBadRequest, "Invalid amount")
		return
	}
	id := chi.URLParam(r, "id")
	err := d.Store.UpdateServiceChargeAmount(ctx, id, amount)
	if errors.Is(err, store.ErrNotFound) {
		httpapi.Error(w, http.StatusNotFound, "Service charge not found")
		return
	}
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	sc, err := d.Store.GetServiceChargeWithEmployee(ctx, id)
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	d.Audit.Log(ctx, c.UserID, c.Role, "SERVICE_CHARGE_UPDATED", id, map[string]float64{"amount": amount})
	httpapi.WriteJSON(w, http.StatusOK, sc)
}

// distributeServiceCharges gives every active employee total_pool for month/year.
// total_pool is the per-employee amount (TS comment), replacing existing rows for that period.
func (d *Deps) distributeServiceCharges(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c := auth.UserFrom(ctx)
	var b map[string]json.RawMessage
	_ = httpapi.DecodeJSON(r, &b)
	month, okM := jsonNumber(b["month"])
	year, okY := jsonNumber(b["year"])
	pool, okP := jsonNumber(b["total_pool"])
	if !okM || !okY || !okP || month != math.Trunc(month) || year != math.Trunc(year) ||
		month < 1 || month > 12 || year < 2000 || year > 2100 || pool <= 0 {
		httpapi.Error(w, http.StatusBadRequest, "Invalid payload: month, year, total_pool required")
		return
	}
	ids, err := d.Store.ListActiveEmployeeIDs(ctx)
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	if len(ids) == 0 {
		httpapi.Error(w, http.StatusBadRequest, "No active employees found")
		return
	}
	per := math.Round(pool*100) / 100
	if err := d.Store.ReplaceServiceChargesForPeriod(ctx, int(month), int(year), ids, per); err != nil {
		d.dbError(w, r, err)
		return
	}
	d.Audit.Log(ctx, c.UserID, c.Role, "SERVICE_CHARGE_DISTRIBUTED", "", map[string]any{
		"month": int(month), "year": int(year), "total_pool": pool, "per_employee": per, "employee_count": len(ids),
	})
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{
		"message":        fmt.Sprintf("Distributed THB %s across %d employees", format.Number(pool), len(ids)),
		"per_employee":   per,
		"employee_count": len(ids),
		"month":          int(month),
		"year":           int(year),
	})
}

func (d *Deps) deleteServiceCharge(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c := auth.UserFrom(ctx)
	id := chi.URLParam(r, "id")
	if err := d.Store.DeleteServiceCharge(ctx, id); err != nil {
		d.dbError(w, r, err)
		return
	}
	d.Audit.Log(ctx, c.UserID, c.Role, "SERVICE_CHARGE_DELETED", id, nil)
	httpapi.WriteJSON(w, http.StatusOK, map[string]string{"message": "Service charge deleted"})
}
