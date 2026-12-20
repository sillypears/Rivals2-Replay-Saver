package main

import (
	_ "embed"

	"fyne.io/fyne/v2"
)

var (
	//go:embed assets/icon-active.svg
	iconActiveSVG []byte
	//go:embed assets/icon-idle.svg
	iconIdleSVG []byte

	iconActive = fyne.NewStaticResource("icon-active.svg", iconActiveSVG)
	iconIdle   = fyne.NewStaticResource("icon-idle.svg", iconIdleSVG)
)
