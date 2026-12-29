package jwt

import (
	"github.com/miruken-go/miruken/security/jwt/v2/jwks"
	"github.com/miruken-go/miruken/v2/setup"
)

// Installer enables jwt authentication.
type Installer struct{}

func (i *Installer) DependsOn() []setup.Feature {
	return []setup.Feature{jwks.Feature()}
}

func (i *Installer) Install(b *setup.Builder) error {
	if b.Tag(&featureTag) {
		b.Specs(&LoginModule{})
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
