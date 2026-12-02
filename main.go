package main

import (
	"embed"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"n2n-edge/internal/winutil"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	single, ok, _ := winutil.AcquireSingleInstance("Local\\N2NEdgePro_SingleInstance_Mutex", AppName)
	if !ok {
		return
	}
	defer single.Release()

	app, err := NewApp()
	if err != nil {
		println("Error:", err.Error())
		return
	}

	err = wails.Run(&options.App{
		Title:            AppName,
		Width:            760,
		Height:           570,
		MinWidth:         740,
		MinHeight:        550,
		Frameless:        true,
		BackgroundColour: &options.RGBA{R: 17, G: 20, B: 28, A: 255},
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		OnStartup:     app.startup,
		OnBeforeClose: app.beforeClose,
		OnShutdown:    app.shutdown,
		Bind: []interface{}{
			app,
		},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			DisableWindowIcon:    false,
			Theme:                windows.SystemDefault,
		},
	})
	if err != nil {
		println("Error:", err.Error())
	}
}
