ALTER TABLE driver_vehicle ADD COLUMN vehicle_type VARCHAR(30);
UPDATE driver_vehicle AS dv SET vehicle_type = v.code
FROM vehicles AS v WHERE v.id = dv.vehicle_type_id;
ALTER TABLE driver_vehicle
    ALTER COLUMN vehicle_type SET NOT NULL,
    ADD CONSTRAINT vehicles_vehicle_type_check
        CHECK (vehicle_type IN ('CAR', 'TUK_TUK', 'MOTORBIKE', 'VAN')),
    DROP COLUMN vehicle_type_id;

DROP TABLE vehicles;
ALTER TABLE driver_vehicle RENAME TO vehicles;
ALTER INDEX driver_vehicle_driver_id_idx RENAME TO vehicles_driver_id_idx;

