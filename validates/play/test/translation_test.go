package test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/go-playground/locales/en"
	ut "github.com/go-playground/universal-translator"
	translations "github.com/go-playground/validator/v10/translations/en"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/miruken-go/miruken/v2/validates"
	play "github.com/miruken-go/miruken/validates/play/v2"
	"github.com/stretchr/testify/require"
)

type (
	OrderItem struct {
		Code string `json:"code" validate:"required"`
	}

	Order struct {
		Items []OrderItem `json:"items" validate:"dive"`
	}
)

func TestTranslationChangesOnlyTheMessage(t *testing.T) {
	universal := ut.New(en.New(), en.New())
	translator, _ := universal.GetTranslator("en")

	for name, test := range map[string]struct {
		translate bool
		message   string
	}{
		"Plain":      {false, "failed on the 'required' tag"},
		"Translated": {true, "code is a required field"},
	} {
		t.Run(name, func(t *testing.T) {
			handler, err := setup.New(play.Feature(func(i *play.Installer) {
				// Messages may use other names than the paths do.
				i.Validator().RegisterTagNameFunc(func(f reflect.StructField) string {
					return strings.Split(f.Tag.Get("json"), ",")[0]
				})
				if test.translate {
					require.NoError(t, translations.RegisterDefaultTranslations(
						i.Validator(), translator))
					i.UseTranslator(translator)
				}
			})).Context()
			require.NoError(t, err)

			outcome, _, err := validates.Constraints(handler,
				&Order{Items: []OrderItem{{}}})
			require.NoError(t, err)
			failures := outcome.Path("Items.0").FieldErrors("Code")
			require.Len(t, failures, 1, "%v", outcome)
			require.ErrorContains(t, failures[0], test.message)
		})
	}
}
