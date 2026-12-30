package either

type (
	// Monad holds one of two values: a left, conventionally a failure, or a
	// right.  The zero value is a left holding the zero value of L.
	Monad[L, R any] struct {
		left    L
		right   R
		isRight bool
	}
)

// Left returns a Monad with a left value.  The right type cannot be inferred
// from val, so it is given first: Left[time.Time](candidate).
func Left[R, L any](val L) Monad[L, R] {
	return Monad[L, R]{left: val}
}

// Right returns a Monad with a right value.  The left type cannot be inferred
// from val, so it is given first: Right[string](when).
func Right[L, R any](val R) Monad[L, R] {
	return Monad[L, R]{right: val, isRight: true}
}

// Seq returns next, unless e is a left, which is kept.
func Seq[L, R, R2 any](e Monad[L, R], next Monad[L, R2]) Monad[L, R2] {
	if e.isRight {
		return next
	}
	return Left[R2](e.left)
}

// Map (map/fmap) applies f to a right value.
func Map[L, R, R2 any](e Monad[L, R], f func(R) R2) Monad[L, R2] {
	if f == nil {
		panic("f cannot be nil")
	}
	if e.isRight {
		return Right[L](f(e.right))
	}
	return Left[R2](e.left)
}

// Apply (apply/<*>/ap) applies the function in e to the value in f.
func Apply[L, R, R2 any](e Monad[L, func(R) R2], f Monad[L, R]) Monad[L, R2] {
	if e.isRight {
		return Map(f, e.right)
	}
	return Left[R2](e.left)
}

// FlatMap (flatMap/bind/chain/liftM) applies f to a right value.
func FlatMap[L, R, R2 any](e Monad[L, R], f func(R) Monad[L, R2]) Monad[L, R2] {
	if f == nil {
		panic("f cannot be nil")
	}
	if e.isRight {
		return f(e.right)
	}
	return Left[R2](e.left)
}

// MapLeft applies f to a left value.
func MapLeft[L, L2, R any](e Monad[L, R], f func(L) L2) Monad[L2, R] {
	if f == nil {
		panic("f cannot be nil")
	}
	if e.isRight {
		return Right[L2](e.right)
	}
	return Left[R](f(e.left))
}

// Fold (fold/either) reduces either side to a value.  A nil function gives the
// zero value for its side.
func Fold[L, R, A any](e Monad[L, R], l func(L) A, r func(R) A) A {
	var a A
	switch {
	case e.isRight:
		if r != nil {
			a = r(e.right)
		}
	case l != nil:
		a = l(e.left)
	}
	return a
}

// Match calls the function for the side held, if it is not nil.
func Match[L, R any](e Monad[L, R], l func(L), r func(R)) {
	switch {
	case e.isRight:
		if r != nil {
			r(e.right)
		}
	case l != nil:
		l(e.left)
	}
}
