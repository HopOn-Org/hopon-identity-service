package handler

import (
	"context"
	"errors"
	"hopon-identity-service/internal/adapter/inbound/http/middleware"
	"hopon-identity-service/internal/domain"
	"hopon-identity-service/internal/usecase/user"
	"io"
	"net/http"
)

type UserProfileGetter interface {
	Execute(context.Context, string) (domain.User, error)
}
type UserProfileUpdater interface {
	Execute(context.Context, string, user.UpdateProfileInput) (domain.User, error)
}
type UserHandler struct {
	get         UserProfileGetter
	update      UserProfileUpdater
	photo       UserPhotoUploader
	removePhoto UserPhotoRemover
}

type UserPhotoRemover interface {
	Execute(context.Context, string) (domain.User, error)
}

func (h *UserHandler) WithPhotoRemover(remove UserPhotoRemover) *UserHandler {
	h.removePhoto = remove
	return h
}

func (h *UserHandler) RemovePhoto(w http.ResponseWriter, r *http.Request) {
	principal, ok := middleware.CurrentUser(r.Context())
	if !ok {
		profileError(w, domain.ErrUnauthorized)
		return
	}
	if h.removePhoto == nil {
		http.Error(w, "Photo storage unavailable", http.StatusServiceUnavailable)
		return
	}
	profile, err := h.removePhoto.Execute(r.Context(), principal.KeycloakID)
	switch {
	case errors.Is(err, user.ErrPhotoStorage):
		http.Error(w, "Photo storage unavailable", http.StatusServiceUnavailable)
	case errors.Is(err, user.ErrPhotoConflict):
		http.Error(w, "Photo changed; retry removal", http.StatusConflict)
	case err != nil:
		profileError(w, err)
	default:
		writeJSON(w, http.StatusOK, userResponse(profile))
	}
}

type UserPhotoUploader interface {
	Execute(context.Context, string, []byte) (domain.User, error)
}

func NewUserHandler(get UserProfileGetter, update UserProfileUpdater, photo ...UserPhotoUploader) *UserHandler {
	h := &UserHandler{get: get, update: update}
	if len(photo) > 0 {
		h.photo = photo[0]
	}
	return h
}

func (h *UserHandler) UploadPhoto(w http.ResponseWriter, r *http.Request) {
	principal, ok := middleware.CurrentUser(r.Context())
	if !ok {
		profileError(w, domain.ErrUnauthorized)
		return
	}
	if h.photo == nil {
		http.Error(w, "Photo storage unavailable", http.StatusServiceUnavailable)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, user.MaxPhotoBytes+(64<<10))
	err := r.ParseMultipartForm(user.MaxPhotoBytes + (64 << 10))
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, "Photo exceeds 5 MiB", http.StatusRequestEntityTooLarge)
		} else {
			http.Error(w, "Expected multipart form with one photo", http.StatusBadRequest)
		}
		return
	}
	if len(r.MultipartForm.Value) != 0 || len(r.MultipartForm.File) != 1 || len(r.MultipartForm.File["photo"]) != 1 {
		http.Error(w, "Expected exactly one file named photo", http.StatusBadRequest)
		return
	}
	file, header, err := r.FormFile("photo")
	if err != nil {
		http.Error(w, "Missing photo", http.StatusBadRequest)
		return
	}
	defer file.Close()
	if header.Size > user.MaxPhotoBytes {
		http.Error(w, "Photo exceeds 5 MiB", http.StatusRequestEntityTooLarge)
		return
	}
	data, err := io.ReadAll(io.LimitReader(file, user.MaxPhotoBytes+1))
	if err != nil {
		http.Error(w, "Invalid photo", http.StatusBadRequest)
		return
	}
	profile, err := h.photo.Execute(r.Context(), principal.KeycloakID, data)
	switch {
	case errors.Is(err, user.ErrPhotoTooLarge):
		http.Error(w, "Photo exceeds 5 MiB", http.StatusRequestEntityTooLarge)
	case errors.Is(err, user.ErrPhotoStorage):
		http.Error(w, "Photo storage unavailable", http.StatusServiceUnavailable)
	case errors.Is(err, user.ErrPhotoConflict):
		http.Error(w, "Photo changed; retry upload", http.StatusConflict)
	case err != nil:
		profileError(w, err)
	default:
		writeJSON(w, http.StatusOK, userResponse(profile))
	}
}

func (h *UserHandler) GetProfile(w http.ResponseWriter, r *http.Request) {
	principal, ok := middleware.CurrentUser(r.Context())
	if !ok {
		profileError(w, domain.ErrUnauthorized)
		return
	}
	if h.get == nil {
		http.Error(w, "Profile service unavailable", http.StatusServiceUnavailable)
		return
	}
	profile, err := h.get.Execute(r.Context(), principal.KeycloakID)
	if err != nil {
		profileError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, userResponse(profile))
}

func (h *UserHandler) UpdateProfile(w http.ResponseWriter, r *http.Request) {
	principal, ok := middleware.CurrentUser(r.Context())
	if !ok {
		profileError(w, domain.ErrUnauthorized)
		return
	}
	if h.update == nil {
		http.Error(w, "Profile service unavailable", http.StatusServiceUnavailable)
		return
	}
	var body struct {
		FirstName string  `json:"first_name"`
		LastName  string  `json:"last_name"`
		Email     *string `json:"email"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	profile, err := h.update.Execute(r.Context(), principal.KeycloakID, user.UpdateProfileInput{FirstName: body.FirstName, LastName: body.LastName, Email: body.Email})
	if err != nil {
		profileError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, userResponse(profile))
}

func UserSample(w http.ResponseWriter, r *http.Request) {
	writeSampleResponse(w, "user")
}
