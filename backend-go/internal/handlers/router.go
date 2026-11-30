package handlers

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/cors"

	"certiflow/backend/internal/auth"
	"certiflow/backend/internal/httpapi"
)

func NewRouter(d *Deps) http.Handler {
	r := chi.NewRouter()
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   d.Config.FrontendOrigins,
		AllowedMethods:   []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE"},
		AllowedHeaders:   []string{"*"},
		AllowCredentials: true,
		MaxAge:           600,
	}))
	r.Use(httpapi.RequestLogger(d.Log), httpapi.Recoverer(d.Log, d.Config.IsDevelopment()), httpapi.SecureHeaders)

	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		httpapi.WriteJSON(w, http.StatusOK, map[string]string{
			"status": "ok", "service": "certiflow-backend-go", "timestamp": time.Now().UTC().Format(time.RFC3339Nano),
		})
	})

	authn := auth.Authenticate([]byte(d.Config.JWTSecret))
	r.Route("/api/auth", func(r chi.Router) {
		r.Post("/login", d.login)
		r.With(authn).Post("/change-password", d.changePassword)
		r.Post("/logout", d.logout)
	})
	r.Route("/api/employee", func(r chi.Router) {
		r.Use(authn)
		d.employeeRoutes(r)
	})
	r.Route("/api/admin", func(r chi.Router) {
		r.Use(authn, auth.RequireRole(auth.RoleSuperAdmin, auth.RoleGeneralAdmin))
		d.adminRequestRoutes(r)
		d.adminUserRoutes(r)
		// Admin route groups added by later tasks go below this line.
	})
	return r
}
