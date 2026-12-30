package test

import (
	"fmt"
	"testing"
	"time"

	"github.com/miruken-go/miruken/v2/either"
	"github.com/stretchr/testify/assert"
)

func tryParseDate(
	candidate string,
	layouts ...string,
) either.Monad[string, time.Time] {
	for _, layout := range layouts {
		if t, err := time.Parse(layout, candidate); err == nil {
			return either.Right[string](t)
		}
	}
	return either.Left[time.Time](candidate)
}

func tryParseDuration(
	candidate string,
) either.Monad[string, time.Duration] {
	if d, err := time.ParseDuration(candidate); err == nil {
		return either.Right[string](d)
	}
	return either.Left[time.Duration](candidate)
}

func daysForward(d time.Duration) either.Monad[string, float64] {
	if d < 0 {
		return either.Left[float64](fmt.Sprintf("negative duration not allowed: %v.", d))
	}
	return either.Right[string](d.Hours() / 24)
}

func nat(d float64) either.Monad[string, int] {
	if d != float64(int64(d)) {
		return either.Left[int](fmt.Sprintf("non-integers not allowed: {%v}.", d))
	}
	if d < 1 {
		return either.Left[int](fmt.Sprintf("non-positive numbers not allowed: {%v}.", d))
	}
	return either.Right[string](int(d))
}

func Test_Map(t *testing.T) {
	t.Run("Left", func(t *testing.T) {
		dt := tryParseDate("ABC", "2006-01-02")
		result := either.Fold(dt,
			func(_ string) time.Time { return time.Time{} },
			func(_ time.Time) time.Time { panic("unexpected") })
		assert.True(t, result.IsZero())
	})

	t.Run("Right", func(t *testing.T) {
		dt := tryParseDate("2022-07-19", "2006-01-02")
		ts := tryParseDuration("2h")
		nested := either.Map(dt, func(t time.Time) either.Monad[string, time.Time] {
			return either.Map(ts, t.Add)
		})
		flattened := either.Fold(nested,
			func(c string) either.Monad[string, time.Time] {
				return either.Left[time.Time](c)
			},
			func(e either.Monad[string, time.Time]) either.Monad[string, time.Time] {
				return e
			})

		result := either.Fold(flattened,
			func(_ string) time.Time { panic("unexpected") },
			func(t time.Time) time.Time { return t })

		assert.Equal(t, time.Date(2022, 7, 19, 2, 0, 0, 0, time.UTC), result)
	})
}

func Test_FlatMap(t *testing.T) {
	t.Run("Right", func(t *testing.T) {
		dt := tryParseDate("2022-07-19", "2006-01-02")
		ts := tryParseDuration("2h")
		var flattened = either.FlatMap(dt, func(t time.Time) either.Monad[string, time.Time] {
			return either.Map(ts, t.Add)
		})
		result := either.Fold(flattened,
			func(_ string) time.Time { panic("unexpected") },
			func(t time.Time) time.Time { return t })

		assert.Equal(t, time.Date(2022, 7, 19, 2, 0, 0, 0, time.UTC), result)
	})
}

func Test_Laws(t *testing.T) {
	t.Run("Left Identity", func(t *testing.T) {
		testCases := []string{
			"3h",
			"5h30m40s",
			"foo",
		}
		ret := func(s string) either.Monad[string, string] {
			return either.Right[string](s)
		}
		h := tryParseDuration
		for _, test := range testCases {
			if either.FlatMap(ret(test), h) != h(test) {
				t.Errorf("left identity failed for %q", test)
			}
		}
	})

	t.Run("Right Identity", func(t *testing.T) {
		testCases := []string{
			"02 Jan 06 15:04 MST",
			"19 Jul 19 04:30 CST",
			"bar",
		}
		f := func(s string) either.Monad[string, time.Time] {
			return tryParseDate(s, time.RFC822)
		}
		ret := func(t time.Time) either.Monad[string, time.Time] {
			return either.Right[string](t)
		}
		for _, test := range testCases {
			m := f(test)
			if either.FlatMap(m, ret) != m {
				t.Errorf("Right identity failed for %q", test)
			}
		}
	})

	t.Run("Associativity", func(t *testing.T) {
		testCases := []string{
			"2h",
			"-5h30m40s",
			"-4h5m30s",
			"0",
			"foo",
		}
		f := tryParseDuration
		g := daysForward
		h := nat
		for _, test := range testCases {
			m := f(test)
			if either.FlatMap(either.FlatMap(m, g), h) !=
				either.FlatMap(m, func(x time.Duration) either.Monad[string, int] {
					return either.FlatMap(g(x), h)
				}) {
				t.Errorf("Associativity failed for %q", test)
			}
		}
	})
}

func Test_LeftIsKept(t *testing.T) {
	failed := either.Left[int]("no")
	five := either.Right[string](5)
	double := either.Right[string](func(i int) int { return i * 2 })

	assert.Equal(t, failed, either.Map(failed, func(i int) int { return i + 1 }))
	assert.Equal(t, failed, either.Seq(failed, five))
	assert.Equal(t, five, either.Seq(either.Right[string](true), five))
	assert.Equal(t, either.Right[string](10), either.Apply(double, five))
	assert.Equal(t, failed, either.Apply(double, failed))
	assert.Equal(t, either.Left[int](2),
		either.MapLeft(failed, func(s string) int { return len(s) }))
	assert.Equal(t, either.Right[int](5),
		either.MapLeft(five, func(s string) int { return len(s) }))

	var seen []any
	either.Match(failed, func(s string) { seen = append(seen, s) }, nil)
	either.Match(five, nil, func(i int) { seen = append(seen, i) })
	either.Match(five, func(string) { panic("unexpected") }, nil)
	assert.Equal(t, []any{"no", 5}, seen)

	var zero either.Monad[string, int]
	assert.Equal(t, either.Left[int](""), zero, "the zero value is a left")
}
