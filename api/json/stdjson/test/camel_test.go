package test

import (
	"testing"

	"github.com/miruken-go/miruken/v2/api/json/stdjson"
	"github.com/stretchr/testify/assert"
)

func TestCamelCaseName(t *testing.T) {
	for name, expected := range map[string]string{
		"":                 "",
		"Name":             "name",
		"FirstName":        "firstName",
		"firstName":        "firstName",
		"Id":               "id",
		"ID":               "id",
		"IDs":              "ids",
		"URI":              "uri",
		"TeamID":           "teamId",
		"BaseURL":          "baseUrl",
		"URLValue":         "urlValue",
		"JwksJSON":         "jwksJson",
		"OpenIDConnectURL": "openIdConnectUrl",
		"SHA256":           "sha256",
		"APIService1":      "apiService1",
		"XAxis":            "xAxis",
		"@type":            "@type",
	} {
		assert.Equal(t, expected, stdjson.CamelCaseName(name), name)
	}
}
