package test

import (
	"bytes"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/miruken-go/miruken/v2"
	"github.com/miruken-go/miruken/v2/api"
	"github.com/miruken-go/miruken/v2/api/json/stdjson"
	"github.com/miruken-go/miruken/v2/context"
	"github.com/miruken-go/miruken/v2/creates"
	"github.com/miruken-go/miruken/v2/maps"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/suite"
)

//go:generate $GOPATH/bin/miruken -tests

type (
	PlayerMapper struct{}

	PlayerData struct {
		ID   int32
		Name string
	}

	TeamData struct {
		ID      int32
		Name    string
		Players []PlayerData
	}

	TypeIDMapper struct{}
)

// PlayerMapper

func (m *PlayerMapper) ToPlayerJSON(
	_ *struct {
		maps.It
		maps.Format `to:"application/json"`
	}, data PlayerData,
) []byte {
	return fmt.Appendf(nil, "{\"id\":%v,\"name\":%q}", data.ID, strings.ToUpper(data.Name))
}

func (m *TypeIDMapper) PlayerDotNet(
	_ *struct {
		maps.It
		maps.Format `to:"type:info:dotnet"`
	}, _ PlayerData,
) api.TypeFieldInfo {
	return api.TypeFieldInfo{TypeField: "$type", TypeValue: "Player,TeamApi"}
}

func (m *TypeIDMapper) TeamDotNet(
	_ *struct {
		maps.It
		maps.Format `to:"type:info:dotnet"`
	}, _ TeamData,
) api.TypeFieldInfo {
	return api.TypeFieldInfo{TypeField: "$type", TypeValue: "Team,TeamApi"}
}

func (m *TypeIDMapper) CreateTeam(
	_ *struct {
		creates.It `key:"test.TeamData"`
	},
) *TeamData {
	return new(TeamData)
}

type StdJSONTestSuite struct {
	suite.Suite
}

func (suite *StdJSONTestSuite) Setup() *context.Context {
	ctx, _ := setup.New(
		TestFeature,
		stdjson.Feature()).
		Specs(&api.GoPolymorphism{}).
		Context()
	return ctx
}

func (suite *StdJSONTestSuite) TestJson() {
	suite.Run("It", func() {
		handler := suite.Setup()

		suite.Run("typeInfo", func() {
			suite.Run("TypeId", func() {
				info, _, _, err := maps.Out[api.TypeFieldInfo](
					handler, PlayerData{}, maps.To("type:info:dotnet", nil))
				suite.Nil(err)
				suite.Equal("$type", info.TypeField)
				suite.Equal("Player,TeamApi", info.TypeValue)
			})
		})

		suite.Run("Json", func() {
			suite.Run("ToJsonBytesStruct", func() {
				data := struct {
					Name string
					Age  int
				}{
					"John Smith",
					23,
				}
				b, _, _, err := maps.Out[[]byte](handler, data, api.ToJSON)
				suite.Nil(err)
				suite.Equal("{\"Name\":\"John Smith\",\"Age\":23}", string(b))
			})

			suite.Run("ToJsonBytesPrimitive", func() {
				b, _, _, err := maps.Out[[]byte](handler, 12, api.ToJSON)
				suite.Nil(err)
				suite.Equal("12", string(b))

				b, _, _, err = maps.Out[[]byte](handler, "hello", api.ToJSON)
				suite.Nil(err)
				suite.Equal("\"hello\"", string(b))
			})

			suite.Run("ToJsonBytesArray", func() {
				b, _, _, err := maps.Out[[]byte](handler, []int{1, 2, 3}, api.ToJSON)
				suite.Nil(err)
				suite.Equal("[1,2,3]", string(b))

				b, _, _, err = maps.Out[[]byte](handler, []string{"A", "B", "C"}, api.ToJSON)
				suite.Nil(err)
				suite.Equal("[\"A\",\"B\",\"C\"]", string(b))

				b, _, _, err = maps.Out[[]byte](handler, []any{nil}, api.ToJSON)
				suite.Nil(err)
				suite.Equal("[null]", string(b))
			})

			suite.Run("ToJsonBytesWithIndent", func() {
				data := struct {
					Name string
					Age  int
				}{
					"Sarah Conner",
					38,
				}
				b, _, _, err := maps.Out[[]byte](
					miruken.BuildUp(handler, miruken.Options(stdjson.Options{Indent: "  "})),
					data, api.ToJSON)
				suite.Nil(err)
				suite.Equal("{\n  \"Name\": \"Sarah Conner\",\n  \"Age\": 38\n}", string(b))
			})

			suite.Run("ToJsonBytesMap", func() {
				data := map[string]any{
					"ID":   2,
					"Name": "George Best",
				}
				b, _, _, err := maps.Out[[]byte](handler, data, api.ToJSON)
				suite.Nil(err)
				suite.Equal("{\"ID\":2,\"Name\":\"George Best\"}", string(b))
			})

			suite.Run("ToJsonBytesTransformers", func() {
				data := TeamData{
					ID:   9,
					Name: "Breakaway",
					Players: []PlayerData{
						{1, "Sean Rose"},
						{4, "Mark Kingston"},
						{8, "Michael Binder"},
					},
				}
				b, _, _, err := maps.Out[[]byte](
					miruken.BuildUp(handler, stdjson.CamelCase),
					data, api.ToJSON)
				suite.Nil(err)
				suite.Equal("{\"id\":9,\"name\":\"Breakaway\",\"players\":[{\"id\":1,\"name\":\"Sean Rose\"},{\"id\":4,\"name\":\"Mark Kingston\"},{\"id\":8,\"name\":\"Michael Binder\"}]}", string(b))
			})

			suite.Run("ToJsonBytesTyped", func() {
				data := TeamData{
					ID:   9,
					Name: "Breakaway",
					Players: []PlayerData{
						{1, "Sean Rose"},
						{4, "Mark Kingston"},
						{8, "Michael Binder"},
					},
				}
				b, _, _, err := maps.Out[[]byte](
					miruken.BuildUp(handler, api.Polymorphic),
					data, api.ToJSON)
				suite.Nil(err)
				suite.Equal("{\"@type\":\"test.TeamData\",\"ID\":9,\"Name\":\"Breakaway\",\"Players\":[{\"ID\":1,\"Name\":\"Sean Rose\"},{\"ID\":4,\"Name\":\"Mark Kingston\"},{\"ID\":8,\"Name\":\"Michael Binder\"}]}", string(b))
			})

			suite.Run("ToJsonBytesTypedPrimitive", func() {
				b, _, _, err := maps.Out[[]byte](
					miruken.BuildUp(handler, api.Polymorphic),
					22, api.ToJSON)
				suite.Nil(err)
				suite.Equal("22", string(b))

				b, _, _, err = maps.Out[[]byte](
					miruken.BuildUp(handler, api.Polymorphic),
					"World", api.ToJSON)
				suite.Nil(err)
				suite.Equal("\"World\"", string(b))
			})

			suite.Run("ToJsonBytesTypedArray", func() {
				b, _, _, err := maps.Out[[]byte](
					miruken.BuildUp(handler, api.Polymorphic),
					[]int{2, 4, 6}, api.ToJSON)
				suite.Nil(err)
				suite.Equal("{\"@type\":\"[]int\",\"@values\":[2,4,6]}", string(b))

				b, _, _, err = maps.Out[[]byte](
					miruken.BuildUp(handler, api.Polymorphic),
					[]string{"X", "Y", "Z"}, api.ToJSON)
				suite.Equal("{\"@type\":\"[]string\",\"@values\":[\"X\",\"Y\",\"Z\"]}", string(b))

				b, _, _, err = maps.Out[[]byte](
					miruken.BuildUp(handler, api.Polymorphic),
					[]any{nil}, api.ToJSON)
				suite.Nil(err)
				suite.Equal("{\"@type\":\"[]interface {}\",\"@values\":[null]}", string(b))

				b, _, _, err = maps.Out[[]byte](
					miruken.BuildUp(handler, api.Polymorphic),
					[]TeamData{{ID: 9, Name: "Breakaway", Players: []PlayerData{
						{1, "Sean Rose"},
						{4, "Mark Kingston"},
						{8, "Michael Binder"},
					},
					}}, api.ToJSON)
				suite.Equal("{\"@type\":\"[]test.TeamData\",\"@values\":[{\"ID\":9,\"Name\":\"Breakaway\",\"Players\":[{\"ID\":1,\"Name\":\"Sean Rose\"},{\"ID\":4,\"Name\":\"Mark Kingston\"},{\"ID\":8,\"Name\":\"Michael Binder\"}]}]}", string(b))

				b, _, _, err = maps.Out[[]byte](
					miruken.BuildUp(handler, api.Polymorphic),
					[]any{TeamData{ID: 9, Name: "Breakaway", Players: []PlayerData{
						{1, "Sean Rose"},
						{4, "Mark Kingston"},
						{8, "Michael Binder"},
					},
					}}, api.ToJSON)
				suite.Equal("{\"@type\":\"[]interface {}\",\"@values\":[{\"@type\":\"test.TeamData\",\"ID\":9,\"Name\":\"Breakaway\",\"Players\":[{\"ID\":1,\"Name\":\"Sean Rose\"},{\"ID\":4,\"Name\":\"Mark Kingston\"},{\"ID\":8,\"Name\":\"Michael Binder\"}]}]}", string(b))

				x := []int{1, 2}
				y := []TeamData{{
					ID:      1,
					Name:    "Craig",
					Players: nil,
				}}
				fmt.Printf("%T - %v\n", x, reflect.TypeFor[[]int]().String())
				fmt.Printf("%T - %v\n", y, reflect.TypeFor[[]TeamData]().String())
			})

			suite.Run("ToJsonBytesTypedIndent", func() {
				data := TeamData{
					ID:   9,
					Name: "Breakaway",
					Players: []PlayerData{
						{1, "Sean Rose"},
						{4, "Mark Kingston"},
						{8, "Michael Binder"},
					},
				}
				b, _, _, err := maps.Out[[]byte](
					miruken.BuildUp(handler,
						api.Polymorphic,
						miruken.Options(stdjson.Options{Prefix: "abc", Indent: "def"})),
					data, api.ToJSON)
				suite.Nil(err)
				suite.Equal("{\nabcdef\"@type\": \"test.TeamData\",\nabcdef\"ID\": 9,\nabcdef\"Name\": \"Breakaway\",\nabcdef\"Players\": [\nabcdefdef{\nabcdefdefdef\"ID\": 1,\nabcdefdefdef\"Name\": \"Sean Rose\"\nabcdefdef},\nabcdefdef{\nabcdefdefdef\"ID\": 4,\nabcdefdefdef\"Name\": \"Mark Kingston\"\nabcdefdef},\nabcdefdef{\nabcdefdefdef\"ID\": 8,\nabcdefdefdef\"Name\": \"Michael Binder\"\nabcdefdef}\nabcdef]\nabc}", string(b))
			})

			suite.Run("ToJsonBytesTypedOverrideTypeId", func() {
				data := TeamData{
					ID:   9,
					Name: "Breakaway",
					Players: []PlayerData{
						{1, "Sean Rose"},
						{4, "Mark Kingston"},
						{8, "Michael Binder"},
					},
				}
				b, _, _, err := maps.Out[[]byte](
					miruken.BuildUp(handler, miruken.Options(api.Options{
						Polymorphism:   miruken.Set(api.PolymorphismRoot),
						TypeInfoFormat: "type:info:dotnet",
					})),
					data, api.ToJSON)
				suite.Nil(err)
				suite.Equal("{\"$type\":\"Team,TeamApi\",\"ID\":9,\"Name\":\"Breakaway\",\"Players\":[{\"ID\":1,\"Name\":\"Sean Rose\"},{\"ID\":4,\"Name\":\"Mark Kingston\"},{\"ID\":8,\"Name\":\"Michael Binder\"}]}", string(b))
			})

			suite.Run("ToJsonBytesTypedTransformers", func() {
				data := TeamData{
					ID:   14,
					Name: "Liverpool",
				}
				b, _, _, err := maps.Out[[]byte](
					miruken.BuildUp(handler, api.Polymorphic, stdjson.CamelCase),
					data, api.ToJSON)
				suite.Nil(err)
				suite.Equal("{\"@type\":\"test.TeamData\",\"id\":14,\"name\":\"Liverpool\",\"players\":null}", string(b))
			})

			suite.Run("ToJsonBytesOverride", func() {
				data := PlayerData{
					ID:   1,
					Name: "Tim Howard",
				}

				b, _, _, err := maps.Out[[]byte](handler, data, api.ToJSON)
				suite.Nil(err)
				suite.Equal("{\"id\":1,\"name\":\"TIM HOWARD\"}", string(b))
			})

			suite.Run("ToJsonWriter", func() {
				data := struct {
					Name string
					Age  int
				}{
					"James Webb",
					85,
				}
				writer, _, _, err := maps.Out[io.Writer](handler, data, api.ToJSON)
				b := writer.(*bytes.Buffer)
				suite.Nil(err)
				suite.Equal("{\"Name\":\"James Webb\",\"Age\":85}\n", b.String())
			})

			suite.Run("ToJsonIntoWriter", func() {
				data := struct {
					Name string
					Age  int
				}{
					"James Webb",
					85,
				}
				var b bytes.Buffer
				_, _, err := maps.Into(handler, data, new(io.Writer(&b)), api.ToJSON)
				suite.Nil(err)
				suite.Equal("{\"Name\":\"James Webb\",\"Age\":85}\n", b.String())
			})

			suite.Run("ToJsonIntoWriterIndent", func() {
				data := struct {
					Name string
					Age  int
				}{
					"James Webb",
					85,
				}
				var b bytes.Buffer
				_, _, err := maps.Into(
					miruken.BuildUp(handler, miruken.Options(stdjson.Options{Indent: "  "})),
					data, new(io.Writer(&b)), api.ToJSON)
				suite.Nil(err)
				suite.Equal("{\n  \"Name\": \"James Webb\",\n  \"Age\": 85\n}\n", b.String())
			})

			suite.Run("ToJsonIntoWriterTransformers", func() {
				data := TeamData{
					ID:   15,
					Name: "Breakaway",
					Players: []PlayerData{
						{1, "Sean Rose"},
						{4, "Mark Kingston"},
						{8, "Michael Binder"},
					},
				}
				var b bytes.Buffer
				_, _, err := maps.Into(
					miruken.BuildUp(handler, stdjson.CamelCase),
					data, new(io.Writer(&b)), api.ToJSON)
				suite.Nil(err)
				suite.Equal("{\"id\":15,\"name\":\"Breakaway\",\"players\":[{\"id\":1,\"name\":\"Sean Rose\"},{\"id\":4,\"name\":\"Mark Kingston\"},{\"id\":8,\"name\":\"Michael Binder\"}]}\n", b.String())
			})

			suite.Run("ToJsonIntoWriterJsonTyped", func() {
				data := TeamData{
					ID:   15,
					Name: "Breakaway",
					Players: []PlayerData{
						{1, "Sean Rose"},
						{4, "Mark Kingston"},
						{8, "Michael Binder"},
					},
				}
				var b bytes.Buffer
				_, _, err := maps.Into(
					miruken.BuildUp(handler, api.Polymorphic),
					data, new(io.Writer(&b)), api.ToJSON)
				suite.Nil(err)
				suite.Equal("{\"@type\":\"test.TeamData\",\"ID\":15,\"Name\":\"Breakaway\",\"Players\":[{\"ID\":1,\"Name\":\"Sean Rose\"},{\"ID\":4,\"Name\":\"Mark Kingston\"},{\"ID\":8,\"Name\":\"Michael Binder\"}]}\n", b.String())
			})

			suite.Run("FromJsonBytesStruct", func() {
				type Data struct {
					Name string
					Age  int
				}
				b := []byte("{\"Name\":\"Ralph Hall\",\"Age\":84}")
				data, _, _, err := maps.Out[Data](handler, b, api.FromJSON)
				suite.Nil(err)
				suite.Equal(Data{Name: "Ralph Hall", Age: 84}, data)
			})

			suite.Run("FromJsonBytesPrimitive", func() {
				i, _, _, err := maps.Out[int](handler, []byte("9"), api.FromJSON)
				suite.Nil(err)
				suite.Equal(9, i)

				s, _, _, err := maps.Out[string](handler, []byte("\"hello\""), api.FromJSON)
				suite.Nil(err)
				suite.Equal("hello", s)
			})

			suite.Run("FromJsonBytesArray", func() {
				ia, _, _, err := maps.Out[[]int](handler, []byte("[3,6,9]"), api.FromJSON)
				suite.Nil(err)
				suite.Equal([]int{3, 6, 9}, ia)

				sa, _, _, err := maps.Out[[]string](handler, []byte("[\"E\",\"F\",\"G\"]"), api.FromJSON)
				suite.Nil(err)
				suite.Equal([]string{"E", "F", "G"}, sa)
			})

			suite.Run("FromJsonBytesMap", func() {
				j := "{\"Name\":\"Ralph Hall\",\"Age\":84}"
				data, _, _, err := maps.Out[map[string]any](handler, []byte(j), api.FromJSON)
				suite.Nil(err)
				suite.Equal(84.0, data["Age"])
				suite.Equal("Ralph Hall", data["Name"])
			})

			suite.Run("FromJsonReader", func() {
				type Data struct {
					Name string
					Age  int
				}
				reader := strings.NewReader("{\"Name\":\"Ralph Hall\",\"Age\":84}")
				data, _, _, err := maps.Out[Data](handler, reader, api.FromJSON)
				suite.Nil(err)
				suite.Equal(Data{Name: "Ralph Hall", Age: 84}, data)
			})

			suite.Run("FromJsonByteBuffer", func() {
				type Data struct {
					Name string
					Age  int
				}
				b := bytes.NewBuffer(make([]byte, 0))
				b.WriteString("{\"Name\":\"Ralph Hall\",\"Age\":84}")
				data, _, _, err := maps.Out[Data](handler, b, api.FromJSON)
				suite.Nil(err)
				suite.Equal(Data{Name: "Ralph Hall", Age: 84}, data)
			})

			suite.Run("FromJsonBytesTyped", func() {
				j := "{\"@type\":\"test.TeamData\",\"ID\":9,\"Name\":\"Liverpool\"}"
				data, _, _, err := maps.Out[*TeamData](
					miruken.BuildUp(handler, api.Polymorphic),
					[]byte(j), api.FromJSON)
				suite.Nil(err)
				suite.NotNil(data)
				suite.Equal(TeamData{ID: 9, Name: "Liverpool"}, *data)
			})

			suite.Run("FromJsonBytesTypedPrimitive", func() {
				i, _, _, err := maps.Out[int](
					miruken.BuildUp(handler, api.Polymorphic),
					[]byte("99"), api.FromJSON)
				suite.Nil(err)
				suite.Equal(99, i)

				s, _, _, err := maps.Out[string](
					miruken.BuildUp(handler, api.Polymorphic),
					[]byte("\"world\""), api.FromJSON)
				suite.Nil(err)
				suite.Equal("world", s)
			})

			suite.Run("FromJsonBytesTypedArray", func() {
				ia, _, _, err := maps.Out[[]int](
					miruken.BuildUp(handler, api.Polymorphic),
					[]byte("[100,200,300]"), api.FromJSON)
				suite.Nil(err)
				suite.Equal([]int{100, 200, 300}, ia)

				sa, _, _, err := maps.Out[[]string](handler, []byte("[\"E\",\"F\",\"G\"]"), api.FromJSON)
				suite.Nil(err)
				suite.Equal([]string{"E", "F", "G"}, sa)

				i8a, _, _, err := maps.Out[[]int8](
					miruken.BuildUp(handler, api.Polymorphic),
					[]byte("{\"@type\":\"[]int8\",\"@values\":[2,4,6]}"), api.FromJSON)
				suite.Nil(err)
				suite.Equal([]int8{2, 4, 6}, i8a)

				sa, _, _, err = maps.Out[[]string](
					miruken.BuildUp(handler, api.Polymorphic),
					[]byte("{\"@type\":\"[]string\",\"@values\":[\"Craig\",\"Brenda\",\"Lauren\"]}"), api.FromJSON)
				suite.Nil(err)
				suite.Equal([]string{"Craig", "Brenda", "Lauren"}, sa)

				ta, _, _, err := maps.Out[[]*TeamData](
					miruken.BuildUp(handler, api.Polymorphic),
					[]byte("{\"@type\":\"[]test.TeamData\",\"@values\":[{\"ID\":9,\"Name\":\"Breakaway\",\"Players\":[{\"ID\":1,\"Name\":\"Sean Rose\"},{\"ID\":4,\"Name\":\"Mark Kingston\"},{\"ID\":8,\"Name\":\"Michael Binder\"}]}]}"), api.FromJSON)
				suite.Nil(err)
				suite.Equal([]*TeamData{{ID: 9, Name: "Breakaway", Players: []PlayerData{
					{1, "Sean Rose"},
					{4, "Mark Kingston"},
					{8, "Michael Binder"},
				}}}, ta)

				ta, _, _, err = maps.Out[[]*TeamData](
					miruken.BuildUp(handler, api.Polymorphic),
					[]byte("[{\"@type\":\"test.TeamData\",\"ID\":9,\"Name\":\"Breakaway\",\"Players\":[{\"ID\":1,\"Name\":\"Luca Schalk\"},{\"ID\":4,\"Name\":\"Brad Bullock\"},{\"ID\":8,\"Name\":\"William Tippet\"}]}]"), api.FromJSON)
				suite.Nil(err)
				suite.Equal([]*TeamData{{ID: 9, Name: "Breakaway", Players: []PlayerData{
					{1, "Luca Schalk"},
					{4, "Brad Bullock"},
					{8, "William Tippet"},
				}}}, ta)

				tp, _, _, err := maps.Out[[]any](
					miruken.BuildUp(handler, api.Polymorphic),
					[]byte("[{\"@type\":\"test.TeamData\",\"ID\":9,\"Name\":\"Breakaway\",\"Players\":[{\"ID\":1,\"Name\":\"Luca Schalk\"},{\"ID\":4,\"Name\":\"Brad Bullock\"},{\"ID\":8,\"Name\":\"William Tippet\"}]}]"), api.FromJSON)
				suite.Nil(err)
				suite.Equal([]any{&TeamData{ID: 9, Name: "Breakaway", Players: []PlayerData{
					{1, "Luca Schalk"},
					{4, "Brad Bullock"},
					{8, "William Tippet"},
				}}}, tp)
			})

			suite.Run("FromJsonReaderTyped", func() {
				reader := strings.NewReader("{\"@type\":\"test.TeamData\",\"ID\":9,\"Name\":\"Manchester United\"}")
				data, _, _, err := maps.Out[*TeamData](
					miruken.BuildUp(handler, api.Polymorphic),
					reader, api.FromJSON)
				suite.Nil(err)
				suite.NotNil(data)
				suite.Equal(TeamData{ID: 9, Name: "Manchester United"}, *data)
			})

			suite.Run("FromJsonReaderTypedLate", func() {
				reader := strings.NewReader("{\"@type\":\"test.TeamData\",\"ID\":11,\"Name\":\"Chelsea\"}")
				late, _, _, err := maps.Out[api.Late](
					miruken.BuildUp(handler, api.Polymorphic),
					reader, api.FromJSON)
				suite.Nil(err)
				suite.NotNil(late)
				suite.IsType(&TeamData{}, late.Value)
				suite.Equal(TeamData{ID: 11, Name: "Chelsea"}, *late.Value.(*TeamData))
			})

			suite.Run("FromJsonBytesNoTypeInfo", func() {
				j := "{\"ID\":23,\"Name\":\"Everton\"}"
				data, _, _, err := maps.Out[*TeamData](
					miruken.BuildUp(handler, api.Polymorphic),
					[]byte(j), api.FromJSON)
				suite.Nil(err)
				suite.NotNil(data)
				suite.Equal(TeamData{ID: 23, Name: "Everton"}, *data)
			})

			suite.Run("FromJsonBytesNoTypeInfoAny", func() {
				j := "{\"ID\":19,\"Name\":\"Wolves\"}"
				dat, _, _, err := maps.Out[any](
					miruken.BuildUp(handler, api.Polymorphic),
					[]byte(j), api.FromJSON)
				suite.Nil(err)
				suite.True(reflect.DeepEqual(map[string]any{
					"ID": float64(19), "Name": "Wolves",
				}, dat))
			})

			suite.Run("FromJsonBytesNoTypeInfoLate", func() {
				j := "{\"ID\":23,\"Name\":\"Everton\"}"
				late, _, _, err := maps.Out[api.Late](
					miruken.BuildUp(handler, api.Polymorphic),
					[]byte(j), api.FromJSON)
				suite.Nil(err)
				suite.True(reflect.DeepEqual(map[string]any{
					"ID": float64(23), "Name": "Everton",
				}, late.Value))
			})

			suite.Run("FromJsonBytesMissingTypeInfo", func() {
				j := "{\"@type\":\"test.Team\",\"ID\":9,\"Name\":\"Leeds United\"}"
				_, _, _, err := maps.Out[*TeamData](
					miruken.BuildUp(handler, api.Polymorphic),
					[]byte(j), api.FromJSON)
				suite.NotNil(err)
			})
		})
	})
}

func TestStdJsonTestSuite(t *testing.T) {
	suite.Run(t, new(StdJSONTestSuite))
}
