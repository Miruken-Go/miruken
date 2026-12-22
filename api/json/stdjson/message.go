package stdjson

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"io"

	"github.com/miruken-go/miruken"
	"github.com/miruken-go/miruken/api"
	"github.com/miruken-go/miruken/maps"
)

// MessageSurrogate is a JSON standard surrogate for api.Message.
type MessageSurrogate struct {
	Payload jsontext.Value `json:"payload"`
}

func (m *SurrogateMapper) EncodeMessage(
	_ *struct {
		maps.Format `to:"application/json"`
	}, msg api.Message,
	it *maps.It,
	ctx miruken.HandleContext,
) (io.Writer, error) {
	if writer, ok := it.Target().(*io.Writer); ok {
		var sur MessageSurrogate
		if payload := msg.Payload; payload != nil {
			pb, _, _, err := maps.Out[[]byte](ctx.Composer, msg.Payload, api.ToJson)
			if err != nil {
				return nil, err
			}
			sur.Payload = pb
		}
		if err := json.MarshalWrite(*writer, sur); err == nil {
			it.TargetForWrite()
			return *writer, err
		}
	}
	return nil, nil
}

func (m *SurrogateMapper) DecodeMessage(
	_ *struct {
		maps.It
		maps.Format `from:"application/json"`
	}, reader io.Reader,
	it *maps.It,
	ctx miruken.HandleContext,
) (msg api.Message, err error) {
	if mp, ok := it.Target().(*api.Message); ok {
		var sur MessageSurrogate
		if err = json.UnmarshalRead(reader, &sur, decodeOptions); err != nil {
			return
		}
		if payload := sur.Payload; payload != nil {
			var late api.Late
			composer := ctx.Composer
			late, _, _, err = maps.Out[api.Late](composer, []byte(payload), api.FromJson)
			if sur, ok := late.Value.(api.Surrogate); ok {
				late.Value, err = sur.Original(composer)
			}
			it.TargetForWrite()
			mp.Payload = late.Value
			msg = *mp
		}
	}
	return
}
