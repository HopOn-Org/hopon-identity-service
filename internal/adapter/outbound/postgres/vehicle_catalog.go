package postgres

import (
	"context"
	"hopon-identity-service/internal/usecase/vehicle"
)

type VehicleCatalogRepository struct{ db DBTX }

func NewVehicleCatalogRepository(db DBTX) *VehicleCatalogRepository {
	return &VehicleCatalogRepository{db}
}

var _ vehicle.CatalogRepository = (*VehicleCatalogRepository)(nil)

func scanCatalog(row rowScanner) (vehicle.CatalogEntry, error) {
	var v vehicle.CatalogEntry
	err := row.Scan(&v.ID, &v.Code, &v.Name)
	return v, mapError(err)
}
func (r *VehicleCatalogRepository) List(ctx context.Context) ([]vehicle.CatalogEntry, error) {
	rows, err := r.db.Query(ctx, `SELECT id, code, name FROM vehicles ORDER BY id`)
	if err != nil {
		return nil, mapError(err)
	}
	defer rows.Close()
	result := []vehicle.CatalogEntry{}
	for rows.Next() {
		v, err := scanCatalog(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, v)
	}
	return result, mapError(rows.Err())
}
func (r *VehicleCatalogRepository) Create(ctx context.Context, in vehicle.CatalogInput) (vehicle.CatalogEntry, error) {
	return scanCatalog(r.db.QueryRow(ctx, `INSERT INTO vehicles(code, name) VALUES($1,$2) RETURNING id, code, name`, in.Code, in.Name))
}
func (r *VehicleCatalogRepository) Update(ctx context.Context, id int, in vehicle.CatalogInput) (vehicle.CatalogEntry, error) {
	return scanCatalog(r.db.QueryRow(ctx, `UPDATE vehicles SET code=$2, name=$3 WHERE id=$1 RETURNING id, code, name`, id, in.Code, in.Name))
}

func (r *VehicleCatalogRepository) Exists(ctx context.Context, id int, code string) (bool, error) {
	var exists bool
	err := r.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM vehicles WHERE id=$1 AND code=$2)`, id, code).Scan(&exists)
	return exists, mapError(err)
}
