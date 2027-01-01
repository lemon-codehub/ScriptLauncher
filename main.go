package main

import (
	"log"
	"os"

	"scriptlauncher/internal/desktop"
	"scriptlauncher/internal/launcher"
)

func main() {
	if len(os.Args) > 1 {
		os.Exit(launcher.RunCLI(os.Args[1:], os.Stdout, os.Stderr, launcher.NewLauncherService))
	}
	service, err := launcher.NewLauncherService()
	if err != nil {
		log.Fatal(err)
	}
	err = desktop.Run(service)
	if closeErr := service.Close(); closeErr != nil {
		log.Print(closeErr)
	}
	if err != nil {
		log.Fatal(err)
	}
}
