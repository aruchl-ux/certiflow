// Package generator builds a request's PDF, stores it, and records the signed URL.
package generator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"certiflow/backend/internal/docgen"
	"certiflow/backend/internal/store"
)

const (
	Bucket       = "documents"
	SignedURLTTL = 72 * time.Hour
)

type ObjectStore interface {
	EnsureBucket(ctx context.Context, bucket string) error
	Upload(ctx context.Context, bucket, name, contentType string, data []byte) error
	SignedURL(ctx context.Context, bucket, name string, expiresIn int) (string, error)
}

type Generator struct {
	st      *store.Store
	objects ObjectStore
	log     *slog.Logger
	now     func() time.Time
}

func New(st *store.Store, objects ObjectStore, log *slog.Logger) *Generator {
	return &Generator{st: st, objects: objects, log: log, now: time.Now}
}

// Generate renders and uploads the document for requestID. It never changes status.
func (g *Generator) Generate(ctx context.Context, requestID string) error {
	req, err := g.st.GetRequest(ctx, requestID)
	if err != nil {
		return fmt.Errorf("load request %s: %w", requestID, err)
	}
	if !docgen.Supported(req.DocType) {
		g.log.Info("doc type has no generator; left for HR", "request", requestID, "doc_type", req.DocType)
		return nil
	}
	emp, err := g.st.GetEmployeeByID(ctx, req.EmployeeID)
	if err != nil {
		return fmt.Errorf("load employee for request %s: %w", requestID, err)
	}
	var sc *store.ServiceCharge
	if docgen.NeedsServiceCharge(req.DocType) {
		sc, err = g.st.LatestServiceCharge(ctx, emp.ID)
		if errors.Is(err, store.ErrNotFound) {
			sc, err = nil, nil
		}
		if err != nil {
			return fmt.Errorf("load service charge: %w", err)
		}
	}

	now := g.now().UTC()
	pdf, err := docgen.Render(paragraphs(req, emp, sc, templateFields(req.TemplateFields), now))
	if err != nil {
		return err
	}

	name := req.ID + ".pdf"
	if err := g.objects.EnsureBucket(ctx, Bucket); err != nil {
		g.log.Warn("ensure bucket failed; trying upload anyway", "err", err)
	}
	if err := g.objects.Upload(ctx, Bucket, name, "application/pdf", pdf); err != nil {
		return fmt.Errorf("upload %s: %w", name, err)
	}
	url, err := g.objects.SignedURL(ctx, Bucket, name, int(SignedURLTTL.Seconds()))
	if err != nil {
		return fmt.Errorf("sign %s: %w", name, err)
	}
	var scID *string
	if sc != nil {
		scID = &sc.ID
	}
	return g.st.SetRequestFile(ctx, req.ID, url, now.Add(SignedURLTTL), scID)
}

func paragraphs(req *store.DocumentRequest, emp *store.Employee, sc *store.ServiceCharge, tf map[string]string, now time.Time) []docgen.Para {
	e := docgen.EmployeeInfo{
		Prefix: deref(emp.Prefix), FirstName: emp.FirstName, LastName: emp.LastName,
		Position: deref(emp.Position), Department: deref(emp.Department),
		EmploymentDate: emp.EmploymentDate, ResignationDate: emp.ResignationDate,
	}
	if emp.Salary != nil {
		e.Salary = *emp.Salary
	}
	var sci *docgen.ServiceChargeInfo
	if sc != nil {
		sci = &docgen.ServiceChargeInfo{Month: sc.Month, Year: sc.Year, Amount: sc.Amount}
	}
	switch req.DocType {
	case docgen.DocSalaryCert:
		return docgen.SalaryCert(docgen.NewSalaryData(e, sci, tf, now))
	case docgen.DocEmpCert:
		return docgen.EmpCert(docgen.NewEmpCertData(e, tf, now))
	default:
		return docgen.VisaLetter(docgen.NewVisaData(e, sci, docgen.VisaInfo{
			CreatedAt: req.CreatedAt, Country: deref(req.CountryPreferTravel), OnDutyDate: deref(req.OnDutyDate),
			DepartureDate: req.DepartureDate, LastTravelDate: req.LastTravelDate, ArrivalDate: req.ArrivalDate,
		}))
	}
}

// templateFields keeps string values only (the API only accepts strings; older rows may differ).
func templateFields(raw json.RawMessage) map[string]string {
	if len(raw) == 0 {
		return nil
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return nil
	}
	out := map[string]string{}
	for k, v := range m {
		if s, ok := v.(string); ok {
			out[k] = s
		}
	}
	return out
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
