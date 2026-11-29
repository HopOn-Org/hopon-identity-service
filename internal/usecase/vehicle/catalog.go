package vehicle

import (
	"context"
	"hopon-identity-service/internal/domain"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

type CatalogEntry struct {
	ID   int    `json:"id"`
	Code string `json:"code"`
	Name string `json:"name"`
}
type CatalogInput struct {
	Code string `json:"code"`
	Name string `json:"name"`
}
type CatalogRepository interface {
	Exists(context.Context, int, string) (bool, error)
	List(context.Context) ([]CatalogEntry, error)
	Create(context.Context, CatalogInput) (CatalogEntry, error)
	Update(context.Context, int, CatalogInput) (CatalogEntry, error)
}
type CatalogService struct{ repository CatalogRepository }

func NewCatalogService(repository CatalogRepository) *CatalogService {
	return &CatalogService{repository}
}

var catalogCode = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,29}$`)

func ValidTypeCode(code string) bool { return catalogCode.MatchString(code) }
func normalizeCatalog(in CatalogInput) (CatalogInput, error) {
	in.Code = strings.ToUpper(strings.TrimSpace(in.Code))
	in.Name = strings.TrimSpace(in.Name)
	if !ValidTypeCode(in.Code) || in.Name == "" || utf8.RuneCountInString(in.Name) > 100 || strings.ContainsFunc(in.Name, unicode.IsControl) {
		return in, domain.ErrInvalidInput
	}
	return in, nil
}
func (s *CatalogService) List(ctx context.Context) ([]CatalogEntry, error) {
	return s.repository.List(ctx)
}
func (s *CatalogService) Create(ctx context.Context, in CatalogInput) (CatalogEntry, error) {
	in, err := normalizeCatalog(in)
	if err != nil {
		return CatalogEntry{}, err
	}
	return s.repository.Create(ctx, in)
}
func (s *CatalogService) Update(ctx context.Context, id int, in CatalogInput) (CatalogEntry, error) {
	if id < 1 {
		return CatalogEntry{}, domain.ErrInvalidInput
	}
	in, err := normalizeCatalog(in)
	if err != nil {
		return CatalogEntry{}, err
	}
	return s.repository.Update(ctx, id, in)
}

// Validate checks catalog membership, rather than only checking code syntax.
func (s *CatalogService) Validate(ctx context.Context, id int, code string) (bool, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	if id < 1 || !ValidTypeCode(code) {
		return false, nil
	}
	return s.repository.Exists(ctx, id, code)
}
