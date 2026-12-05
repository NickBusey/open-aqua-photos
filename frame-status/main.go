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
	executable, err := os.Executable()
	if err != nil {
		log.Fatal(err)
	}
	workingDirectory, err := os.Getwd()
	if err != nil {
		log.Fatal(err)
	}
	legacyInventory, provisioning := appPaths(executable, workingDirectory)
	var inventory string
	if override := os.Getenv("AQUA_FRAMES_FILE"); override != "" {
		inventory, err = filepath.Abs(override)
	} else {
		inventory, err = userInventory(legacyInventory)
	}
	if err != nil {
		log.Fatal(err)
	}
	if override := os.Getenv("AQUA_PROVISIONING_DIR"); override != "" {
		provisioning, err = filepath.Abs(override)
		if err != nil {
			log.Fatal(err)
		}
	}

	frames := &FrameService{inventory: inventory, provisioning: provisioning}
	if cache, err := os.UserCacheDir(); err == nil {
		frames.thumbnails = &frameThumbnailCache{dir: filepath.Join(cache, "open-aqua-photos", "thumbnails")}
	}
	app := application.New(application.Options{
		Name: "Open Aqua Photos",
		Services: []application.Service{
			application.NewService(frames),
			application.NewService(&SetupService{directory: provisioning, inventory: inventory}),
		},
		Assets: application.AssetOptions{Handler: frames.assets(application.AssetFileServerFS(frontend))},
	})
	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "Open Aqua Photos", Width: 880, Height: 640,
		MinWidth: 380, MinHeight: 420,
	})
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
