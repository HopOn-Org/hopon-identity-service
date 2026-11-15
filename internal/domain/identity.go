package domain

type Identity struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Enabled  bool   `json:"enabled"`
}

type IdentityRole string

const (
	IdentityRolePassenger IdentityRole = "PASSENGER"
	IdentityRoleDriver    IdentityRole = "DRIVER"
)
