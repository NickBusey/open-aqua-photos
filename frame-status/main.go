package main

import (
	"embed"
	"log"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var frontend embed.FS

func main() {
	inventory := os.Getenv("AQUA_FRAMES_FILE")
	if inventory == "" {
		inventory = "frames.json"
	}

	inventory, err := filepath.Abs(inventory)
	if err != nil {
		log.Fatal(err)
	}
	provisioning := os.Getenv("AQUA_PROVISIONING_DIR")
	if provisioning == "" {
		provisioning = "../provisioning"
	}
	provisioning, err = filepath.Abs(provisioning)
	if err != nil {
		log.Fatal(err)
	}

	app := application.New(application.Options{
		Name: "Aqua Frame Status",
		Services: []application.Service{
			application.NewService(&FrameService{inventory: inventory}),
			application.NewService(&SetupService{directory: provisioning, inventory: inventory}),
		},
		Assets: application.AssetOptions{Handler: application.AssetFileServerFS(frontend)},
	})
	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "Aqua Frame Status", Width: 880, Height: 640,
		MinWidth: 380, MinHeight: 420,
	})
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
