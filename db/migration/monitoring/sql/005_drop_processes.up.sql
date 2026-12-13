-- Process lists are no longer kept (nothing reads them).
ALTER TABLE "measurements" DROP COLUMN "processes";
