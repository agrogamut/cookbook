ALTER TABLE child_growth_measurement
    ADD COLUMN measurement_position text
        CHECK (measurement_position IN ('recumbent', 'standing')),
    ADD COLUMN edema boolean;
