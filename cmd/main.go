package main

import (
	"log"
	"tunely/internal/app"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	updaternative "github.com/egoist/mygo/plugins/updater/native"
)

func main() {
	a := &app.App{}

	mygo.App.SetName("Tunely")
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	mygo.Use(updaternative.New(updater.Options{Language: "en"}))
	mygo.App.WhenReady(func() {
		if err := a.Start(); err != nil {
			log.Fatal(err)
		}
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}

	a.Shutdown()
	a.Wait()
}
