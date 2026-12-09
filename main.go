package main

import (
	"embed"
	"log"

	"example.com/mga-omr-scanner/internal/appconfig"
	"example.com/mga-omr-scanner/internal/applog"
	"example.com/mga-omr-scanner/internal/management"
	"example.com/mga-omr-scanner/internal/storage"
	"example.com/mga-omr-scanner/internal/template"
	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	config, err := appconfig.Load()
	if err != nil {
		log.Fatal(err)
	}

	logger, closeLog, err := applog.Open(config.DataDirectory)
	if err != nil {
		log.Fatal(err)
	}
	defer closeLog()

	db, err := storage.Open(config.DatabaseFile)
	if err != nil {
		logger.Error("database startup failed", "error", err)
		log.Fatal(err)
	}
	defer db.Close()
	if err := template.InstallBundled(db); err != nil {
		logger.Error("template startup failed", "error", err)
		log.Fatal(err)
	}
	logger.Info("application initialized", "database", config.DatabaseFile)

	app := application.New(application.Options{
		Name:        "MGA OMR Scanner",
		Description: "Pemindaian dan koreksi lembar jawaban",
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
	})
	service := management.NewService(db, app.Dialog, config.ScanDirectory)
	app.RegisterService(application.NewService(service))
	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "MGA OMR Scanner",
		Width:            1280,
		Height:           820,
		MinWidth:         800,
		MinHeight:        600,
		StartState:       application.WindowStateMaximised,
		BackgroundColour: application.NewRGB(16, 23, 25),
		URL:              "/",
	})

	if err := app.Run(); err != nil {
		logger.Error("application stopped with an error", "error", err)
		log.Fatal(err)
	}
}
