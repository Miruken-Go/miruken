package httpsrv

import (
	"github.com/miruken-go/miruken/v2/api/http"
	"github.com/miruken-go/miruken/v2/setup"
)

// Installer configures http server support
type Installer struct{}

func (i *Installer) DependsOn() []setup.Feature {
	return []setup.Feature{http.Feature()}
}

func (i *Installer) Install(b *setup.Builder) error {
	if b.Tag(&featureTag) {
		b.Specs(
			&PolyHandler{},
			&StatusCodeMapper{})
	}
	return nil
}

// Feature configures http server support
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
