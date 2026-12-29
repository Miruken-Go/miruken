package test

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/miruken-go/miruken/v2/api"
	"github.com/miruken-go/miruken/v2/cascade"
	context2 "github.com/miruken-go/miruken/v2/context"
	"github.com/miruken-go/miruken/v2/handles"
	"github.com/miruken-go/miruken/v2/promise"
	"github.com/miruken-go/miruken/v2/provides"
	"github.com/miruken-go/miruken/v2/setup"
	"github.com/stretchr/testify/suite"
)

type (
	Reservation struct {
		ID       uuid.UUID
		FlightNo string
	}

	SeatReservation struct {
		ReservationID uuid.UUID
		FlightNo      string
		SeatID        uuid.UUID
	}

	ReserveSeats struct {
		FlightNo string
		Count    int
	}

	SeatReserved struct {
		ReservationID uuid.UUID
		FlightNo      string
		SeatID        uuid.UUID
	}

	ChangeReservedSeat struct {
		ReservationID uuid.UUID
		OldSeatID     uuid.UUID
		NewSeatID     uuid.UUID
	}

	ReservedSeatChanged struct {
		ReservationID uuid.UUID
		OldSeatID     uuid.UUID
		NewSeatID     uuid.UUID
	}

	ReservationHandler struct {
		res map[uuid.UUID]*Reservation
	}

	SeatInventory struct {
		seats map[uuid.UUID][]SeatReservation
	}
)

func (r *ReservationHandler) Constructor() {
	r.res = make(map[uuid.UUID]*Reservation)
}

func (r *ReservationHandler) Reserve(
	_ *handles.It, reserve ReserveSeats,
) (Reservation, *cascade.Messages) {
	reservationID := uuid.New()
	reservation := Reservation{
		ID:       reservationID,
		FlightNo: reserve.FlightNo,
	}
	r.res[reservationID] = &reservation
	seats := make([]any, reserve.Count)
	for i := range reserve.Count {
		seats[i] = SeatReserved{
			ReservationID: reservationID,
			FlightNo:      reserve.FlightNo,
			SeatID:        uuid.New(),
		}
	}
	return reservation, cascade.Post(seats...)
}

func (r *ReservationHandler) ChangeReservedSeat(
	_ *handles.It, change ChangeReservedSeat,
) (*promise.Promise[struct{}], *cascade.Messages) {
	if _, ok := r.res[change.ReservationID]; !ok {
		return promise.Reject[struct{}](
			errors.New("reservation not found")), nil
	}
	return promise.Empty(),
		cascade.Publish(ReservedSeatChanged(change))
}

func (s *SeatInventory) Constructor() {
	s.seats = make(map[uuid.UUID][]SeatReservation)
}

func (s *SeatInventory) Get(
	reservationID uuid.UUID,
) ([]SeatReservation, error) {
	if flight, ok := s.seats[reservationID]; ok {
		return flight, nil
	}
	return nil, errors.New("flight not found")
}

func (s *SeatInventory) Reserved(
	_ *handles.It, reserved SeatReserved,
) error {
	resID := reserved.ReservationID
	if seats, ok := s.seats[resID]; ok {
		s.seats[resID] = append(seats,
			SeatReservation{resID, reserved.FlightNo, reserved.SeatID})
	} else {
		s.seats[resID] = []SeatReservation{
			{resID, reserved.FlightNo, reserved.SeatID}}
	}
	return nil
}

func (s *SeatInventory) Changed(
	_ *handles.It, changed ReservedSeatChanged,
) *promise.Promise[struct{}] {
	resID := changed.ReservationID
	if seats, ok := s.seats[resID]; ok {
		for i, s := range seats {
			if s.SeatID == changed.OldSeatID {
				seats[i].SeatID = changed.NewSeatID
				break
			}
		}
	}
	return promise.Empty()
}

type CascadeTestSuite struct {
	suite.Suite
	specs []any
}

func (suite *CascadeTestSuite) SetupTest() {
	suite.specs = []any{
		&ReservationHandler{},
		&SeatInventory{},
	}
}

func (suite *CascadeTestSuite) Setup(specs ...any) (*context2.Context, error) {
	if len(specs) == 0 {
		specs = suite.specs
	}
	return setup.New().Specs(specs...).Context()
}

func (suite *CascadeTestSuite) TestCascade() {
	suite.Run("Post", func() {
		handler, _ := suite.Setup()
		reservation, _, err := api.Send[Reservation](handler, ReserveSeats{
			FlightNo: "UA 123",
			Count:    5,
		})
		suite.Nil(err)
		suite.NotNil(reservation)

		inventory, _, ok, err := provides.Type[*SeatInventory](handler)
		suite.True(ok)
		suite.Nil(err)
		suite.NotNil(inventory)
		seats, err := inventory.Get(reservation.ID)
		suite.Nil(err)
		suite.Len(seats, 5)

		for _, seat := range seats {
			suite.Equal("UA 123", seat.FlightNo)
			suite.Equal(reservation.ID, seat.ReservationID)
		}
	})

	suite.Run("Publish", func() {
		handler, _ := suite.Setup()
		reservation, _, err := api.Send[Reservation](handler,
			ReserveSeats{
				FlightNo: "AA 139",
				Count:    3,
			})
		suite.Nil(err)
		suite.NotNil(reservation)

		inventory, _, _, err := provides.Type[*SeatInventory](handler)
		seats, err := inventory.Get(reservation.ID)

		newSeatID := uuid.New()
		pc, err := api.Post(handler,
			ChangeReservedSeat{
				ReservationID: reservation.ID,
				OldSeatID:     seats[0].SeatID,
				NewSeatID:     newSeatID,
			})
		suite.Nil(err)
		suite.NotNil(pc)
		_, err = pc.Await()
		suite.Nil(err)

		seats, err = inventory.Get(reservation.ID)
		suite.Nil(err)
		suite.Equal(newSeatID, seats[0].SeatID)
	})
}

func TestCascadeTestSuite(t *testing.T) {
	suite.Run(t, new(CascadeTestSuite))
}
