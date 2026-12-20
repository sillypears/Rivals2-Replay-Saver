package main

import (
	_ "embed"

	"fyne.io/fyne/v2"
)

var (
	iconActiveSVG []byte
	iconIdleSVG []byte

	iconActive = fyne.NewStaticResource("icon-active.svg", iconActiveSVG)
	iconIdle   = fyne.NewStaticResource("icon-idle.svg", iconIdleSVG)
)
