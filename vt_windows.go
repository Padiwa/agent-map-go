package main

import (
	"os"

	"golang.org/x/sys/windows"
)

// La console Windows n'interprète les couleurs ANSI que si on le lui demande.
func enableANSI() {
	h := windows.Handle(os.Stdout.Fd())
	var mode uint32
	if windows.GetConsoleMode(h, &mode) == nil {
		_ = windows.SetConsoleMode(h, mode|windows.ENABLE_PROCESSED_OUTPUT|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING)
	}
}
