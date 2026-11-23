package driver

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"hopon-identity-service/internal/domain"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type LicenseInput struct {
	LicenseNumber string `json:"license_number"`
	LicenseExpiry string `json:"license_expiry"`
}
type VehicleInput struct {
	RegistrationNumber string             `json:"registration_number"`
	VehicleType        domain.VehicleType `json:"vehicle_type"`
	Make               string             `json:"make"`
	Model              string             `json:"model"`
	ManufactureYear    *int16             `json:"manufacture_year"`
	Color              *string            `json:"color"`
}
type ReviewInput struct {
	Status domain.VerificationStatus `json:"status"`
	Reason string                    `json:"reason"`
}

var ErrIncomplete = errors.New("driver application incomplete")
var ErrStorage = errors.New("driver document storage unavailable")

func clean(value string, max int) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || utf8.RuneCountInString(value) > max || strings.ContainsFunc(value, unicode.IsControl) {
		return "", domain.ErrInvalidInput
	}
	return value, nil
}
func mutable(a *Application) error {
	if a.Driver.VerificationStatus == domain.VerificationSuspended {
		return domain.ErrForbidden
	}
	return nil
}
func resetDriver(a *Application) {
	a.Driver.VerificationStatus = domain.VerificationPending
	a.Driver.SubmittedAt = nil
	a.Driver.ReviewedBy = nil
	a.Driver.ReviewedAt = nil
	a.Driver.RejectionReason = nil
}
func resetVehicle(v *VehicleApplication) {
	v.Vehicle.VerificationStatus = domain.VerificationPending
	v.Vehicle.ReviewedBy = nil
	v.Vehicle.ReviewedAt = nil
	v.Vehicle.RejectionReason = nil
}
func event(a *Application, kind, id, action string, old, new domain.VerificationStatus, reason string) {
	before, _ := json.Marshal(map[string]any{"status": old})
	after, _ := json.Marshal(map[string]any{"status": new})
	var why *string
	if reason != "" {
		why = &reason
	}
	a.Events = append(a.Events, domain.IdentityAuditLog{EntityType: kind, EntityID: &id, Action: action, OldValues: before, NewValues: after, Reason: why})
}

func (s *Service) SaveLicense(ctx context.Context, subject string, input LicenseInput) (Application, error) {
	number, err := clean(input.LicenseNumber, 50)
	if err != nil {
		return Application{}, err
	}
	expiry, err := time.Parse("2006-01-02", input.LicenseExpiry)
	if err != nil || !validDate(&expiry, s.now()) {
		return Application{}, domain.ErrInvalidInput
	}
	return s.store.Mutate(ctx, subject, "", false, func(a *Application, actor string) error {
		if err := mutable(a); err != nil {
			return err
		}
		old := a.Driver.VerificationStatus
		changed := a.Driver.LicenseNumber == nil || *a.Driver.LicenseNumber != number || a.Driver.LicenseExpiry == nil || a.Driver.LicenseExpiry.Format("2006-01-02") != expiry.Format("2006-01-02")
		if !changed {
			return nil
		}
		a.Driver.LicenseNumber = &number
		a.Driver.LicenseExpiry = &expiry
		resetDriver(a)
		for i := range a.Documents {
			d := &a.Documents[i]
			if d.DocumentType == domain.DriverDocumentLicense {
				d.VerificationStatus = domain.VerificationPending
				d.ReviewedBy = nil
				d.ReviewedAt = nil
				d.RejectionReason = nil
			}
		}
		event(a, "driver", a.Driver.ID, "LICENSE_CHANGED", old, a.Driver.VerificationStatus, "")
		return nil
	})
}

var normalizedRegistration = regexp.MustCompile(`^[A-Z0-9]{1,30}$`)

func (s *Service) SaveVehicle(ctx context.Context, subject, id string, input VehicleInput) (Application, error) {
	registration := strings.ToUpper(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '-' {
			return -1
		}
		return r
	}, input.RegistrationNumber))
	if !normalizedRegistration.MatchString(registration) {
		return Application{}, domain.ErrInvalidInput
	}
	switch input.VehicleType {
	case domain.VehicleTypeCar, domain.VehicleTypeTukTuk, domain.VehicleTypeMotorbike, domain.VehicleTypeVan:
	default:
		return Application{}, domain.ErrInvalidInput
	}
	makeValue, err := clean(input.Make, 100)
	if err != nil {
		return Application{}, err
	}
	model, err := clean(input.Model, 100)
	if err != nil {
		return Application{}, err
	}
	if input.ManufactureYear != nil && (*input.ManufactureYear < 1900 || int(*input.ManufactureYear) > s.now().Year()+1) {
		return Application{}, domain.ErrInvalidInput
	}
	var color *string
	if input.Color != nil {
		v, err := clean(*input.Color, 50)
		if err != nil {
			return Application{}, err
		}
		color = &v
	}
	return s.store.Mutate(ctx, subject, "", false, func(a *Application, actor string) error {
		if err := mutable(a); err != nil {
			return err
		}
		index := -1
		for i := range a.Vehicles {
			if a.Vehicles[i].Vehicle.ID == id {
				index = i
			}
		}
		if id != "" && index < 0 {
			return domain.ErrNotFound
		}
		if index < 0 {
			if len(a.Vehicles) >= 10 {
				return domain.ErrInvalidInput
			}
			id = uuid.NewString()
			a.Vehicles = append(a.Vehicles, VehicleApplication{Vehicle: domain.Vehicle{ID: id, DriverID: a.Driver.ID}, Documents: []domain.VehicleDocument{}})
			index = len(a.Vehicles) - 1
		}
		v := &a.Vehicles[index]
		if v.Vehicle.VerificationStatus == domain.VerificationSuspended {
			return domain.ErrForbidden
		}
		old := v.Vehicle.VerificationStatus
		v.Vehicle.RegistrationNumber = registration
		v.Vehicle.VehicleType = input.VehicleType
		v.Vehicle.Make = makeValue
		v.Vehicle.Model = model
		v.Vehicle.ManufactureYear = input.ManufactureYear
		v.Vehicle.Color = color
		resetVehicle(v)
		// Changed vehicle identity/details require the evidence to be reviewed again.
		for i := range v.Documents {
			v.Documents[i].VerificationStatus = domain.VerificationPending
			v.Documents[i].ReviewedBy = nil
			v.Documents[i].ReviewedAt = nil
			v.Documents[i].RejectionReason = nil
		}
		event(a, "vehicle", id, "VEHICLE_CHANGED", old, domain.VerificationPending, "")
		return nil
	})
}

func (s *Service) Submit(ctx context.Context, subject string) (Application, error) {
	return s.store.Mutate(ctx, subject, "", false, func(a *Application, actor string) error {
		if err := mutable(a); err != nil {
			return err
		}
		now := s.now().UTC()
		if !a.Driver.HasValidLicense(now) || !driverDocsReady(a.Documents, now, false) {
			return ErrIncomplete
		}
		for _, d := range a.Documents {
			if d.DocumentType == domain.DriverDocumentLicense && (d.ExpiresAt == nil || d.ExpiresAt.Format("2006-01-02") != a.Driver.LicenseExpiry.Format("2006-01-02")) {
				return ErrIncomplete
			}
		}
		complete := false
		for _, v := range a.Vehicles {
			if vehicleDocsReady(v.Documents, now, false) && v.Vehicle.VerificationStatus != domain.VerificationSuspended && v.Vehicle.VerificationStatus != domain.VerificationRejected {
				complete = true
			}
		}
		if !complete {
			return ErrIncomplete
		}
		// Repeated submit must not remove an existing approval or reset review time.
		if a.Driver.IsApproved() || a.Driver.SubmittedAt != nil && a.Driver.VerificationStatus == domain.VerificationPending {
			return nil
		}
		old := a.Driver.VerificationStatus
		resetDriver(a)
		a.Driver.SubmittedAt = &now
		event(a, "driver", a.Driver.ID, "APPLICATION_SUBMITTED", old, domain.VerificationPending, "")
		return nil
	})
}

func (s *Service) Review(ctx context.Context, subject, driverID, vehicleID, documentID, kind string, input ReviewInput) (Application, error) {
	if input.Status != domain.VerificationApproved && input.Status != domain.VerificationRejected && input.Status != domain.VerificationSuspended {
		return Application{}, domain.ErrInvalidInput
	}
	reason := strings.TrimSpace(input.Reason)
	if utf8.RuneCountInString(reason) > 2000 || strings.ContainsRune(reason, '\x00') || (input.Status != domain.VerificationApproved && reason == "") {
		return Application{}, domain.ErrInvalidInput
	}
	return s.store.Mutate(ctx, subject, driverID, true, func(a *Application, actor string) error {
		if actor == a.User.ID {
			return domain.ErrForbidden
		}
		now := s.now().UTC()
		var why *string
		if reason != "" && input.Status != domain.VerificationApproved {
			why = &reason
		}
		switch kind {
		case "driver":
			if input.Status == domain.VerificationApproved {
				eligible := *a
				eligible.Driver.VerificationStatus = domain.VerificationApproved
				if !eligible.Eligibility(now, "").CanAcceptRides {
					return ErrIncomplete
				}
			}
			old := a.Driver.VerificationStatus
			a.Driver.VerificationStatus = input.Status
			a.Driver.ReviewedBy = &actor
			a.Driver.ReviewedAt = &now
			a.Driver.RejectionReason = why
			event(a, kind, a.Driver.ID, "ADMIN_REVIEW", old, input.Status, reason)
		case "driver_document":
			for i := range a.Documents {
				d := &a.Documents[i]
				if d.ID != documentID {
					continue
				}
				if input.Status == domain.VerificationApproved && !validDate(d.ExpiresAt, now) {
					return domain.ErrInvalidInput
				}
				old := d.VerificationStatus
				d.VerificationStatus = input.Status
				d.ReviewedBy = &actor
				d.ReviewedAt = &now
				d.RejectionReason = why
				if input.Status != domain.VerificationApproved && a.Driver.VerificationStatus != domain.VerificationSuspended {
					oldDriverStatus := a.Driver.VerificationStatus
					a.Driver.VerificationStatus = domain.VerificationRejected
					a.Driver.ReviewedBy = &actor
					a.Driver.ReviewedAt = &now
					a.Driver.RejectionReason = why
					event(a, "driver", a.Driver.ID, "DRIVER_EVIDENCE_REJECTED", oldDriverStatus, domain.VerificationRejected, reason)
				}
				event(a, kind, d.ID, "ADMIN_REVIEW", old, input.Status, reason)
				return nil
			}
			return domain.ErrNotFound
		case "vehicle", "vehicle_document":
			for i := range a.Vehicles {
				v := &a.Vehicles[i]
				if v.Vehicle.ID != vehicleID {
					continue
				}
				if kind == "vehicle" {
					if input.Status == domain.VerificationApproved && !vehicleDocsReady(v.Documents, now, true) {
						return ErrIncomplete
					}
					old := v.Vehicle.VerificationStatus
					v.Vehicle.VerificationStatus = input.Status
					v.Vehicle.ReviewedBy = &actor
					v.Vehicle.ReviewedAt = &now
					v.Vehicle.RejectionReason = why
					event(a, kind, vehicleID, "ADMIN_REVIEW", old, input.Status, reason)
					return nil
				}
				for j := range v.Documents {
					d := &v.Documents[j]
					if d.ID != documentID {
						continue
					}
					if input.Status == domain.VerificationApproved && !validDate(d.ExpiresAt, now) {
						return domain.ErrInvalidInput
					}
					old := d.VerificationStatus
					d.VerificationStatus = input.Status
					d.ReviewedBy = &actor
					d.ReviewedAt = &now
					d.RejectionReason = why
					if input.Status != domain.VerificationApproved && v.Vehicle.VerificationStatus != domain.VerificationSuspended {
						oldVehicleStatus := v.Vehicle.VerificationStatus
						v.Vehicle.VerificationStatus = domain.VerificationRejected
						v.Vehicle.ReviewedBy = &actor
						v.Vehicle.ReviewedAt = &now
						v.Vehicle.RejectionReason = why
						event(a, "vehicle", vehicleID, "VEHICLE_EVIDENCE_REJECTED", oldVehicleStatus, domain.VerificationRejected, reason)
					}
					event(a, kind, d.ID, "ADMIN_REVIEW", old, input.Status, reason)
					return nil
				}
				return domain.ErrNotFound
			}
			return domain.ErrNotFound
		default:
			return domain.ErrInvalidInput
		}
		return nil
	})
}
