package bootstrap

import (
	"archive-deacidification-chamber/internal/domain"
	"archive-deacidification-chamber/internal/process"
	"archive-deacidification-chamber/internal/service"
	"archive-deacidification-chamber/internal/storage"
	"os"
)

// Application builds the runnable vertical trace from definitions to repository to service.
func Application() (*service.Service, error) {
	recipe := DefaultRecipe()
	calibrations := DefaultCalibrations()
	catalog, err := service.NewCatalog([]domain.ProcessRecipe{recipe}, calibrations)
	if err != nil {
		return nil, err
	}
	databasePath := os.Getenv("DATABASE_PATH")
	if databasePath == "" {
		databasePath = "data/chamber.db"
	}
	repository, err := storage.OpenSQLite(databasePath, nil)
	if err != nil {
		return nil, err
	}
	return service.New(repository, catalog, process.SystemClock{}, service.RandomIDs{}), nil
}
