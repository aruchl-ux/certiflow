package auth

import (
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	RoleEmployee     = "EMPLOYEE"
	RoleGeneralAdmin = "GENERAL_ADMIN"
	RoleSuperAdmin   = "SUPER_ADMIN"
)

const TokenTTL = 8 * time.Hour

// Payload is the token body and the "user" object in the login response.
type Payload struct {
	UserID             string  `json:"userId"`
	Role               string  `json:"role"`
	EmployeeID         *string `json:"employeeId,omitempty"`
	EmpID              *string `json:"empId,omitempty"`
	Name               string  `json:"name"`
	MustChangePassword bool    `json:"mustChangePassword"`
}

type Claims struct {
	Payload
	jwt.RegisteredClaims
}

func SignToken(secret []byte, p Payload, now time.Time) (string, error) {
	c := Claims{Payload: p, RegisteredClaims: jwt.RegisteredClaims{
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(TokenTTL)),
	}}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(secret)
}

func ParseToken(secret []byte, token string) (*Claims, error) {
	c := &Claims{}
	_, err := jwt.ParseWithClaims(token, c, func(*jwt.Token) (any, error) { return secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired())
	if err != nil {
		return nil, err
	}
	return c, nil
}
