// Package docgen turns employee/request data into certificate text and PDF bytes.
// It is pure: no database or network access.
package docgen

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"certiflow/backend/internal/format"
)

const (
	DocSalaryCert = "salary_cert"
	DocEmpCert    = "emp_cert"
	DocVisaLetter = "visa_letter"
)

func Supported(docType string) bool {
	return slices.Contains([]string{DocSalaryCert, DocEmpCert, DocVisaLetter}, docType)
}

func NeedsServiceCharge(docType string) bool {
	return docType == DocSalaryCert || docType == DocVisaLetter
}

type EmployeeInfo struct {
	Prefix, FirstName, LastName, Position, Department string
	Salary                                            float64
	EmploymentDate, ResignationDate                   *time.Time
}

type ServiceChargeInfo struct {
	Month, Year int
	Amount      float64
}

type VisaInfo struct {
	CreatedAt                                  time.Time
	Country, OnDutyDate                        string
	DepartureDate, LastTravelDate, ArrivalDate *time.Time
}

type SalaryData struct {
	DateNow, Prefix, FirstName, LastName, EmploymentDate, Position, Department string
	Salary, SvcMonthly, SvcPeriod, TotalIncome                                 string
}

type EmpCertData struct {
	DateNow, Prefix, FirstName, LastName, EmploymentDate, LastWorkingDate, Position, Department string
}

type VisaData struct {
	DateNow, Prefix, FirstName, LastName, Position, Department string
	Salary, SvcMonthly, SvcPeriod                              string
	Country, DepartureDate, LastTravelDate, ArrivalDate        string
	OnDutyDate                                                 string
}

func NewSalaryData(e EmployeeInfo, sc *ServiceChargeInfo, tf map[string]string, now time.Time) SalaryData {
	svc := 0.0
	if sc != nil {
		svc = sc.Amount
	}
	return SalaryData{
		DateNow:        format.LongDate(&now),
		Prefix:         resolvePrefix(e, tf),
		FirstName:      e.FirstName,
		LastName:       e.LastName,
		EmploymentDate: dateOrOverride(tf, "employment_date", e.EmploymentDate),
		Position:       e.Position,
		Department:     e.Department,
		Salary:         moneyOrEmpty(e.Salary),
		SvcMonthly:     moneyOrEmpty(svc),
		SvcPeriod:      period(sc),
		TotalIncome:    format.Money(e.Salary + svc),
	}
}

func NewEmpCertData(e EmployeeInfo, tf map[string]string, now time.Time) EmpCertData {
	return EmpCertData{
		DateNow:         format.LongDate(&now),
		Prefix:          resolvePrefix(e, tf),
		FirstName:       e.FirstName,
		LastName:        e.LastName,
		EmploymentDate:  dateOrOverride(tf, "employment_date", e.EmploymentDate),
		LastWorkingDate: dateOrOverride(tf, "last_working_date", e.ResignationDate),
		Position:        e.Position,
		Department:      e.Department,
	}
}

// NewVisaData ignores template_fields, same as the TS buildVisaData.
func NewVisaData(e EmployeeInfo, sc *ServiceChargeInfo, v VisaInfo) VisaData {
	svc := 0.0
	if sc != nil {
		svc = sc.Amount
	}
	return VisaData{
		DateNow:        format.LongDate(&v.CreatedAt),
		Prefix:         strings.ReplaceAll(e.Prefix, "_", "."),
		FirstName:      e.FirstName,
		LastName:       e.LastName,
		Position:       e.Position,
		Department:     e.Department,
		Salary:         moneyOrEmpty(e.Salary),
		SvcMonthly:     moneyOrEmpty(svc),
		SvcPeriod:      period(sc),
		Country:        v.Country,
		DepartureDate:  format.LongDate(v.DepartureDate),
		LastTravelDate: format.LongDate(v.LastTravelDate),
		ArrivalDate:    format.LongDate(v.ArrivalDate),
		OnDutyDate:     format.LongDate(format.ParseDate(v.OnDutyDate)),
	}
}

func resolvePrefix(e EmployeeInfo, tf map[string]string) string {
	if p := tf["prefix"]; p != "" {
		return p
	}
	return strings.ReplaceAll(e.Prefix, "_", ".")
}

func dateOrOverride(tf map[string]string, key string, fallback *time.Time) string {
	if v := tf[key]; v != "" {
		return format.LongDate(format.ParseDate(v))
	}
	return format.LongDate(fallback)
}

func moneyOrEmpty(v float64) string {
	if v == 0 {
		return ""
	}
	return format.Money(v)
}

func period(sc *ServiceChargeInfo) string {
	if sc == nil {
		return ""
	}
	m := sc.Month
	if m < 1 || m > 12 {
		m = 1
	}
	return time.Month(m).String() + " " + strconv.Itoa(sc.Year)
}
