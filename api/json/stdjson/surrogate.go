package stdjson

import "github.com/miruken-go/miruken/v2/creates"

// SurrogateMapper maps concepts to values that are more suitable
// for transmission over a standard polymorphic JSON api.
type SurrogateMapper struct{}

func (m *SurrogateMapper) New(
	_ *struct {
		creates.It `key:"stdjson.ScheduledResult"`
	}, create *creates.It,
) any {
	if create.Key() == "stdjson.ScheduledResult" {
		return new(ScheduledResult)
	}
	return nil
}
