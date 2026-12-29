package api

import (
	"github.com/miruken-go/miruken/v2/setup"
)

// Installer enables core api support.
type Installer struct{}

func (i *Installer) Install(b *setup.Builder) error {
	if b.Tag(&featureTag) {
		b.Specs(
			&Stash{},
			&Scheduler{},
			&PassThroughRouter{},
			&batchRouter{},
			&MultipartMapper{}).
			Handlers(NewStash(true))
	}
	return nil
}

func Feature(config ...func(*Installer)) setup.Feature {
	installer := &Installer{}
	for _, configure := range config {
		if configure != nil {
			configure(installer)
		}
	}
	return installer
}

var featureTag byte
