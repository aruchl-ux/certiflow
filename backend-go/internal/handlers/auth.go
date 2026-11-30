package handlers

import (
	"errors"
	"net/http"

	"certiflow/backend/internal/auth"
	"certiflow/backend/internal/httpapi"
	"certiflow/backend/internal/store"
)

func (d *Deps) login(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	_ = httpapi.DecodeJSON(r, &body) // invalid JSON validates as {} (TS validator behavior)
	errs := map[string]string{}
	if !validEmail(body.Email) {
		errs["email"] = "Invalid email address"
	}
	if body.Password == "" {
		errs["password"] = "Password is required"
	}
	if len(errs) > 0 {
		httpapi.WriteJSON(w, http.StatusBadRequest, map[string]any{
			"success": false, "message": "Validation failed", "errors": map[string]any{"body": errs},
		})
		return
	}

	ctx := r.Context()
	u, err := d.Store.GetUserByEmail(ctx, body.Email)
	if errors.Is(err, store.ErrNotFound) {
		auth.DummyVerify(body.Password)
		httpapi.Error(w, http.StatusUnauthorized, "Invalid credentials")
		return
	}
	if err != nil {
		d.Log.Error("login: load user", "err", err)
		httpapi.Error(w, http.StatusInternalServerError, "Database connection failed")
		return
	}
	ok, upgrade := auth.VerifyPassword(u.Password, body.Password)
	if !ok {
		httpapi.Error(w, http.StatusUnauthorized, "Invalid credentials")
		return
	}
	if upgrade {
		if h, err := auth.HashPassword(body.Password); err != nil {
			d.Log.Warn("login: cannot upgrade legacy hash", "user", u.ID, "err", err)
		} else if err := d.Store.SetPasswordHash(ctx, u.ID, h); err != nil {
			d.Log.Error("login: save upgraded hash", "user", u.ID, "err", err)
		}
	}

	emp, err := d.Store.GetEmployeeByUserID(ctx, u.ID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		d.Log.Error("login: load employee", "err", err)
		httpapi.Error(w, http.StatusInternalServerError, "Database connection failed")
		return
	}
	p := auth.Payload{UserID: u.ID, Role: u.Role, Name: "Admin", MustChangePassword: u.MustChangePassword}
	if emp != nil {
		p.EmployeeID, p.EmpID = &emp.ID, &emp.EmployeeID
		p.Name = emp.FirstName + " " + emp.LastName
	}
	token, err := auth.SignToken([]byte(d.Config.JWTSecret), p, d.now())
	if err != nil {
		d.internal(w, err)
		return
	}
	http.SetCookie(w, d.tokenCookie(token, int(auth.TokenTTL.Seconds())))
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "user": p, "token": token})
}

func (d *Deps) changePassword(w http.ResponseWriter, r *http.Request) {
	var body struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	_ = httpapi.DecodeJSON(r, &body)
	if body.CurrentPassword == "" || body.NewPassword == "" {
		httpapi.Error(w, http.StatusBadRequest, "currentPassword and newPassword are required")
		return
	}
	if len([]rune(body.NewPassword)) < 6 {
		httpapi.Error(w, http.StatusBadRequest, "Password must be at least 6 characters")
		return
	}
	if len(body.NewPassword) > 72 {
		httpapi.Error(w, http.StatusBadRequest, "Password must be at most 72 bytes")
		return
	}

	ctx := r.Context()
	c := auth.UserFrom(ctx)
	u, err := d.Store.GetUserByID(ctx, c.UserID)
	if errors.Is(err, store.ErrNotFound) {
		httpapi.Error(w, http.StatusNotFound, "User not found")
		return
	}
	if err != nil {
		d.dbError(w, r, err)
		return
	}
	if ok, _ := auth.VerifyPassword(u.Password, body.CurrentPassword); !ok {
		httpapi.Error(w, http.StatusUnauthorized, "Current password is incorrect")
		return
	}
	h, err := auth.HashPassword(body.NewPassword)
	if err != nil {
		d.internal(w, err)
		return
	}
	if err := d.Store.ChangePassword(ctx, u.ID, h); err != nil {
		d.dbError(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Password changed successfully"})
}

func (d *Deps) logout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, d.tokenCookie("", -1))
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Logged out successfully"})
}

// tokenCookie builds the auth cookie; login and logout share it so logout clears it cross-site too.
func (d *Deps) tokenCookie(value string, maxAge int) *http.Cookie {
	prod := d.Config.IsProduction()
	sameSite := http.SameSiteLaxMode
	if prod {
		sameSite = http.SameSiteNoneMode
	}
	return &http.Cookie{
		Name: "token", Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: prod, SameSite: sameSite,
	}
}
