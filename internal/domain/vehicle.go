package domain

import "time"

type VehicleType string

const (
	VehicleTypeCar       VehicleType = "CAR"
	VehicleTypeTukTuk    VehicleType = "TUK_TUK"
	VehicleTypeMotorbike VehicleType = "MOTORBIKE"
	VehicleTypeVan       VehicleType = "VAN"
)

type Vehicle struct {
	ID                 string
	DriverID           string
	RegistrationNumber string
	VehicleType        VehicleType
	Make               string
	Model              string
	ManufactureYear    *int16
	Color              *string
	VerificationStatus VerificationStatus
	CreatedAt          time.Time
	UpdatedAt          time.Time
	ReviewedBy         *string
	ReviewedAt         *time.Time
	RejectionReason    *string
}

func (v Vehicle) IsApproved() bool {
	return v.VerificationStatus == VerificationApproved
}
