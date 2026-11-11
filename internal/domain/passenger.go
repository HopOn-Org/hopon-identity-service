package domain

import "time"

type PassengerStatus string

const (
	PassengerStatusActive      PassengerStatus = "ACTIVE"
	PassengerStatusSuspended   PassengerStatus = "SUSPENDED"
	PassengerStatusDeactivated PassengerStatus = "DEACTIVATED"
)

type PassengerProfile struct {
	ID        string
	UserID    string
	Status    PassengerStatus
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (p PassengerProfile) CanRequestRide() bool {
	return p.Status == PassengerStatusActive
}
