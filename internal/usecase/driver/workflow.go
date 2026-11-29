package driver

import (
	"context"
	"hopon-identity-service/internal/domain"
	"time"
)

type VehicleApplication struct {
	Vehicle   domain.Vehicle
	Documents []domain.VehicleDocument
}
type Application struct {
	User      domain.User
	Driver    domain.DriverProfile
	Documents []domain.DriverDocument
	Vehicles  []VehicleApplication
	Events    []domain.IdentityAuditLog
}
type ListedDriver struct {
	domain.DriverProfile
	FirstName string
	LastName  string
}

type WorkflowStore interface {
	View(context.Context, string, string, bool) (Application, error)
	Mutate(context.Context, string, string, bool, func(*Application, string) error) (Application, error)
	List(context.Context, string, domain.VerificationStatus, int, int) ([]ListedDriver, error)
}
type DocumentStorage interface {
	Upload(context.Context, string, string, []byte) (string, error)
	Delete(context.Context, string) error
	Read(context.Context, string) ([]byte, string, error)
}
type Service struct {
	store   WorkflowStore
	storage DocumentStorage
	now     func() time.Time
}

func NewService(store WorkflowStore, storage DocumentStorage) *Service {
	return &Service{store: store, storage: storage, now: time.Now}
}
func (s *Service) View(ctx context.Context, subject, id string, admin bool) (Application, error) {
	return s.store.View(ctx, subject, id, admin)
}
func (s *Service) List(ctx context.Context, subject string, status domain.VerificationStatus, limit, offset int) ([]ListedDriver, error) {
	if (status != "" && !status.IsValid()) || limit < 1 || limit > 100 || offset < 0 {
		return nil, domain.ErrInvalidInput
	}
	return s.store.List(ctx, subject, status, limit, offset)
}

type Eligibility struct {
	CanAcceptRides     bool     `json:"can_accept_rides"`
	Reasons            []string `json:"reasons"`
	EligibleVehicleIDs []string `json:"eligible_vehicle_ids"`
}

func validDate(date *time.Time, now time.Time) bool {
	if date == nil {
		return true
	}
	return date.Format("2006-01-02") >= now.UTC().Format("2006-01-02")
}
func documentStatusReady(status domain.VerificationStatus, approved bool) bool {
	if approved {
		return status == domain.VerificationApproved
	}
	return status == domain.VerificationPending || status == domain.VerificationApproved
}
func driverDocsReady(docs []domain.DriverDocument, now time.Time, approved bool) bool {
	for _, kind := range []domain.DriverDocumentType{domain.DriverDocumentLicense, domain.DriverDocumentNationalID} {
		found := false
		for _, doc := range docs {
			if doc.DocumentType != kind || doc.StorageKey == "" || !validDate(doc.ExpiresAt, now) {
				continue
			}
			if kind == domain.DriverDocumentLicense && doc.ExpiresAt == nil {
				continue
			}
			if documentStatusReady(doc.VerificationStatus, approved) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
func vehicleDocsReady(docs []domain.VehicleDocument, now time.Time, approved bool) bool {
	for _, kind := range []domain.VehicleDocumentType{domain.VehicleDocumentRegistration, domain.VehicleDocumentInsurance} {
		found := false
		for _, doc := range docs {
			if doc.DocumentType != kind || doc.StorageKey == "" || !validDate(doc.ExpiresAt, now) {
				continue
			}
			if kind == domain.VehicleDocumentInsurance && doc.ExpiresAt == nil {
				continue
			}
			if documentStatusReady(doc.VerificationStatus, approved) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
func (a Application) Eligibility(now time.Time, vehicleID string) Eligibility {
	result := Eligibility{Reasons: []string{}, EligibleVehicleIDs: []string{}}
	if !a.User.IsActive() {
		result.Reasons = append(result.Reasons, "ACCOUNT_INACTIVE")
	}
	if !a.Driver.IsApproved() || a.Driver.SubmittedAt == nil {
		result.Reasons = append(result.Reasons, "DRIVER_NOT_APPROVED")
	}
	if !a.Driver.HasValidLicense(now.UTC()) {
		result.Reasons = append(result.Reasons, "LICENSE_MISSING_OR_EXPIRED")
	}
	if !driverDocsReady(a.Documents, now, true) {
		result.Reasons = append(result.Reasons, "DRIVER_DOCUMENTS_NOT_VALID")
	}
	for _, vehicle := range a.Vehicles {
		if (vehicleID == "" || vehicle.Vehicle.ID == vehicleID) && vehicle.Vehicle.IsApproved() && vehicleDocsReady(vehicle.Documents, now, true) {
			result.EligibleVehicleIDs = append(result.EligibleVehicleIDs, vehicle.Vehicle.ID)
		}
	}
	if len(result.EligibleVehicleIDs) == 0 {
		result.Reasons = append(result.Reasons, "NO_APPROVED_VEHICLE_WITH_VALID_DOCUMENTS")
	}
	result.CanAcceptRides = len(result.Reasons) == 0
	return result
}
func (a Application) OnboardingStatus(now time.Time) string {
	if a.Driver.VerificationStatus == domain.VerificationPending && a.Driver.SubmittedAt == nil {
		return "INCOMPLETE"
	}
	if a.Driver.IsApproved() && (!a.Driver.HasValidLicense(now.UTC()) || !driverDocsReady(a.Documents, now, true)) {
		return "EXPIRED"
	}
	return string(a.Driver.VerificationStatus)
}
