package driver

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"github.com/google/uuid"
	"hopon-identity-service/internal/domain"
	"image"
	"image/jpeg"
	"image/png"
	"log/slog"
	"strings"
	"time"
)

const MaxDocumentBytes = 10 << 20

var ErrDocumentTooLarge = errors.New("document exceeds 10 MiB")

func sanitizeDocument(data []byte) ([]byte, string, string, error) {
	if len(data) > MaxDocumentBytes {
		return nil, "", "", ErrDocumentTooLarge
	}
	if bytes.HasPrefix(data, []byte("%PDF-")) && bytes.HasSuffix(bytes.TrimSpace(data), []byte("%%EOF")) {
		return data, "application/pdf", ".pdf", nil
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width < 1 || config.Height < 1 || config.Width > 4096 || config.Height > 4096 || (format != "jpeg" && format != "png") {
		return nil, "", "", domain.ErrInvalidInput
	}
	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", "", domain.ErrInvalidInput
	}
	var clean bytes.Buffer
	mime, extension := "image/jpeg", ".jpg"
	if format == "png" {
		mime, extension = "image/png", ".png"
		err = png.Encode(&clean, decoded)
	} else {
		err = jpeg.Encode(&clean, decoded, &jpeg.Options{Quality: 90})
	}
	if err != nil {
		return nil, "", "", domain.ErrInvalidInput
	}
	if clean.Len() > MaxDocumentBytes {
		return nil, "", "", ErrDocumentTooLarge
	}
	return clean.Bytes(), mime, extension, nil
}

func (s *Service) UploadDocument(ctx context.Context, subject, vehicleID, kind, date string, data []byte) (Application, error) {
	if s.storage == nil {
		return Application{}, ErrStorage
	}
	if vehicleID == "" {
		if kind != string(domain.DriverDocumentLicense) && kind != string(domain.DriverDocumentNationalID) {
			return Application{}, domain.ErrInvalidInput
		}
	} else {
		switch domain.VehicleDocumentType(kind) {
		case domain.VehicleDocumentRegistration, domain.VehicleDocumentInsurance, domain.VehicleDocumentPermit:
		default:
			return Application{}, domain.ErrInvalidInput
		}
	}
	var expiry *time.Time
	if date != "" {
		v, err := time.Parse("2006-01-02", date)
		if err != nil || !validDate(&v, s.now()) {
			return Application{}, domain.ErrInvalidInput
		}
		expiry = &v
	}
	if (kind == string(domain.DriverDocumentLicense) || kind == string(domain.VehicleDocumentInsurance)) && expiry == nil {
		return Application{}, domain.ErrInvalidInput
	}
	initial, err := s.store.View(ctx, subject, "", false)
	if err != nil {
		return Application{}, err
	}
	if err := mutable(&initial); err != nil {
		return Application{}, err
	}
	if vehicleID != "" {
		found := false
		for _, v := range initial.Vehicles {
			if v.Vehicle.ID == vehicleID {
				if v.Vehicle.VerificationStatus == domain.VerificationSuspended {
					return Application{}, domain.ErrForbidden
				}
				found = true
			}
		}
		if !found {
			return Application{}, domain.ErrNotFound
		}
	}
	clean, mime, extension, err := sanitizeDocument(data)
	if err != nil {
		return Application{}, err
	}
	prefix := "driver-documents/" + initial.Driver.ID
	if vehicleID != "" {
		prefix = "vehicle-documents/" + vehicleID
	}
	key := prefix + "/" + rand.Text() + extension
	uploadCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	if _, err := s.storage.Upload(uploadCtx, key, mime, clean); err != nil {
		return Application{}, ErrStorage
	}
	oldKey := ""
	result, err := s.store.Mutate(ctx, subject, "", false, func(a *Application, actor string) error {
		if err := mutable(a); err != nil {
			return err
		}
		if vehicleID == "" {
			if kind == string(domain.DriverDocumentLicense) && (a.Driver.LicenseExpiry == nil || a.Driver.LicenseExpiry.Format("2006-01-02") != date) {
				return domain.ErrInvalidInput
			}
			index := -1
			for i, d := range a.Documents {
				if string(d.DocumentType) == kind {
					index = i
					oldKey = d.StorageKey
				}
			}
			if index < 0 {
				a.Documents = append(a.Documents, domain.DriverDocument{ID: uuid.NewString(), DriverID: a.Driver.ID, DocumentType: domain.DriverDocumentType(kind)})
				index = len(a.Documents) - 1
			}
			d := &a.Documents[index]
			old := d.VerificationStatus
			d.StorageKey = key
			d.ExpiresAt = expiry
			d.VerificationStatus = domain.VerificationPending
			d.ReviewedBy = nil
			d.ReviewedAt = nil
			d.RejectionReason = nil
			oldDriverStatus := a.Driver.VerificationStatus
			resetDriver(a)
			event(a, "driver", a.Driver.ID, "DRIVER_EVIDENCE_CHANGED", oldDriverStatus, domain.VerificationPending, "")
			event(a, "driver_document", d.ID, "DOCUMENT_REPLACED", old, domain.VerificationPending, "")
			return nil
		}
		for i := range a.Vehicles {
			v := &a.Vehicles[i]
			if v.Vehicle.ID != vehicleID {
				continue
			}
			if v.Vehicle.VerificationStatus == domain.VerificationSuspended {
				return domain.ErrForbidden
			}
			index := -1
			for j, d := range v.Documents {
				if string(d.DocumentType) == kind {
					index = j
					oldKey = d.StorageKey
				}
			}
			if index < 0 {
				v.Documents = append(v.Documents, domain.VehicleDocument{ID: uuid.NewString(), VehicleID: vehicleID, DocumentType: domain.VehicleDocumentType(kind)})
				index = len(v.Documents) - 1
			}
			d := &v.Documents[index]
			old := d.VerificationStatus
			d.StorageKey = key
			d.ExpiresAt = expiry
			d.VerificationStatus = domain.VerificationPending
			d.ReviewedBy = nil
			d.ReviewedAt = nil
			d.RejectionReason = nil
			oldVehicleStatus := v.Vehicle.VerificationStatus
			resetVehicle(v)
			event(a, "vehicle", vehicleID, "VEHICLE_EVIDENCE_CHANGED", oldVehicleStatus, domain.VerificationPending, "")
			event(a, "vehicle_document", d.ID, "DOCUMENT_REPLACED", old, domain.VerificationPending, "")
			return nil
		}
		return domain.ErrNotFound
	})
	if err != nil {
		// Preserve an uploaded object on uncertain commit outcomes.
		if errors.Is(err, domain.ErrInvalidInput) || errors.Is(err, domain.ErrForbidden) || errors.Is(err, domain.ErrNotFound) || errors.Is(err, domain.ErrAlreadyExists) || errors.Is(err, domain.ErrAccountSuspended) {
			s.cleanup(key)
		} else {
			slog.Warn("Driver document update failed; object retained for reconciliation", "object_key", key)
		}
		return Application{}, err
	}
	if oldKey != "" {
		s.cleanup(oldKey)
	}
	return result, nil
}
func (s *Service) cleanup(key string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := s.storage.Delete(ctx, key); err != nil {
		slog.Warn("Driver document cleanup failed", "object_key", key)
	}
}

func (s *Service) ReadDocument(ctx context.Context, subject, driverID, vehicleID, documentID string, admin bool) ([]byte, string, error) {
	a, err := s.store.View(ctx, subject, driverID, admin)
	if err != nil {
		return nil, "", err
	}
	key := ""
	if vehicleID == "" {
		for _, doc := range a.Documents {
			if doc.ID == documentID {
				key = doc.StorageKey
			}
		}
	} else {
		for _, v := range a.Vehicles {
			if v.Vehicle.ID != vehicleID {
				continue
			}
			for _, doc := range v.Documents {
				if doc.ID == documentID {
					key = doc.StorageKey
				}
			}
		}
	}
	if key == "" {
		return nil, "", domain.ErrNotFound
	}
	if s.storage == nil {
		return nil, "", ErrStorage
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	data, mime, err := s.storage.Read(ctx, key)
	if err != nil {
		return nil, "", ErrStorage
	}
	if len(data) > MaxDocumentBytes {
		return nil, "", ErrDocumentTooLarge
	}
	if mime != "image/jpeg" && mime != "image/png" && mime != "application/pdf" {
		mime = "application/octet-stream"
	}
	return data, strings.TrimSpace(mime), nil
}
