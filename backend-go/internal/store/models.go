package store

import (
	"encoding/json"
	"time"
)

type User struct {
	ID                  string     `json:"id"`
	Email               string     `json:"email"`
	Password            string     `json:"-"`
	Role                string     `json:"role"`
	MustChangePassword  bool       `json:"must_change_password"`
	FailedLoginAttempts int        `json:"failed_login_attempts"`
	LockoutUntil        *time.Time `json:"lockout_until"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

type Employee struct {
	ID              string     `json:"id"`
	EmployeeID      string     `json:"employee_id"`
	Prefix          *string    `json:"prefix"`
	FirstName       string     `json:"first_name"`
	LastName        string     `json:"last_name"`
	Gender          *string    `json:"gender"`
	ThaiID          *string    `json:"thai_id"`
	PassportNo      *string    `json:"passport_no"`
	Department      *string    `json:"department"`
	Position        *string    `json:"position"`
	Salary          *float64   `json:"salary"`
	EmploymentDate  *time.Time `json:"employment_date"`
	ResignationDate *time.Time `json:"resignation_date"`
	UserID          string     `json:"user_id"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// EmployeeBrief is the Employee(id, employee_id, first_name, last_name, department) embed on service charges.
type EmployeeBrief struct {
	ID         string  `json:"id"`
	EmployeeID string  `json:"employee_id"`
	FirstName  string  `json:"first_name"`
	LastName   string  `json:"last_name"`
	Department *string `json:"department"`
}

// UserWithEmployee is a GET /api/admin/users row. It never includes the password.
type UserWithEmployee struct {
	ID        string    `json:"id"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"created_at"`
	Employee  *Employee `json:"Employee"`
}

type DocumentRequest struct {
	ID                  string          `json:"id"`
	RequestID           string          `json:"request_id"`
	DocType             string          `json:"doc_type"`
	DocLang             string          `json:"doc_lang"`
	Reason              string          `json:"reason"`
	Status              string          `json:"status"`
	FileURL             *string         `json:"file_url"`
	ExpiresAt           *time.Time      `json:"expires_at"`
	TemplateFields      json.RawMessage `json:"template_fields"` // nil marshals as null
	EmployeeID          string          `json:"employee_id"`
	ServiceChargeID     *string         `json:"service_charge_id"`
	OnDutyDate          *string         `json:"on_duty_date"`
	DepartureDate       *time.Time      `json:"departure_date"`
	LastTravelDate      *time.Time      `json:"last_travel_date"`
	ArrivalDate         *time.Time      `json:"arrival_date"`
	CreatedAt           time.Time       `json:"created_at"`
	UpdatedAt           time.Time       `json:"updated_at"`
	CountryPreferTravel *string         `json:"country_prefer_travel"`
}

type RequestWithEmployee struct {
	DocumentRequest
	Employee *Employee `json:"Employee"`
}

type ServiceCharge struct {
	ID         string    `json:"id"`
	EmployeeID string    `json:"employee_id"`
	Month      int       `json:"month"`
	Year       int       `json:"year"`
	Amount     float64   `json:"amount"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type ServiceChargeWithEmployee struct {
	ServiceCharge
	Employee *EmployeeBrief `json:"Employee"`
}

// Request status values ("RequestStatus" enum).
const (
	StatusPending          = "PENDING"
	StatusWaitingForPickup = "WAITING_FOR_PICKUP"
	StatusDone             = "DONE"
)
