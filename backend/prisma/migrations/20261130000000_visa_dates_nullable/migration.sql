-- schema.prisma declares these optional; 20260513161921 created them NOT NULL,
-- which rejects every non-visa request on a migrations-built database.
ALTER TABLE "DocumentRequest" ALTER COLUMN "arrival_date" DROP NOT NULL,
ALTER COLUMN "departure_date" DROP NOT NULL,
ALTER COLUMN "last_travel_date" DROP NOT NULL;
