package validates

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
)

type (
	// Outcome captures structured validation errors.
	Outcome struct { //nolint:errname // a domain concept that is also an error
		lock   sync.RWMutex // async validators add errors at the same time
		errors map[string][]error
	}
)

// Outcome

func (o *Outcome) Valid() bool {
	o.lock.RLock()
	defer o.lock.RUnlock()
	return o.errors == nil
}

func (o *Outcome) Fields() []string {
	o.lock.RLock()
	defer o.lock.RUnlock()
	return slices.Collect(maps.Keys(o.errors))
}

func (o *Outcome) AddError(
	path string,
	err error,
) {
	if err == nil {
		panic("err cannot be nil")
	}
	// Only an Outcome itself is refused.  An error wrapping one is kept whole
	// so its own message survives, at the cost of Path not seeing inside it.
	if _, ok := err.(*Outcome); ok { //nolint:errorlint // a wrapped Outcome stays an ordinary error to keep its message
		panic("cannot add path Outcome directly")
	}
	if parent, key := o.parsePath(path, true); parent == o {
		o.lock.Lock()
		defer o.lock.Unlock()
		if o.errors == nil {
			o.errors = map[string][]error{key: {err}}
		} else {
			o.errors[key] = append(o.errors[key], err)
		}
	} else {
		parent.AddError(key, err)
	}
}

func (o *Outcome) FieldErrors(
	path string,
) []error {
	if parent, key := o.parsePath(path, true); parent == nil {
		return nil
	} else if parent != o {
		return parent.FieldErrors(key)
	}
	o.lock.RLock()
	defer o.lock.RUnlock()
	if o.errors != nil {
		if errs, found := o.errors[path]; found {
			return errs
		}
	}
	return nil
}

func (o *Outcome) Path(
	path string,
) *Outcome {
	if parent, key := o.parsePath(path, false); parent == o {
		return o.childPath(key, false)
	} else if parent != nil {
		return parent.Path(key)
	}
	return nil
}

func (o *Outcome) RequirePath(
	path string,
) *Outcome {
	parent, key := o.parsePath(path, true)
	if parent == o {
		return o.childPath(key, true)
	}

	return parent.RequirePath(key)
}

func (o *Outcome) Error() string {
	o.lock.RLock()
	defer o.lock.RUnlock()
	errs := o.errors
	if len(errs) == 0 {
		return ""
	}

	keys := slices.Collect(maps.Keys(errs))
	slices.Sort(keys)

	var s strings.Builder
	for i, key := range keys {
		if i > 0 {
			s.WriteString("; ")
		}
		_, _ = fmt.Fprintf(&s, "%v: ", key)
		for ii, err := range errs[key] {
			if ii > 0 {
				s.WriteString(", ")
			}
			if vr, ok := err.(*Outcome); ok { //nolint:errorlint // a wrapped Outcome stays an ordinary error to keep its message
				_, _ = fmt.Fprintf(&s, "(%v)", vr.Error())
			} else {
				s.WriteString(err.Error())
			}
		}
	}
	return s.String()
}

func (o *Outcome) childPath(
	key string,
	require bool,
) *Outcome {
	o.lock.Lock()
	defer o.lock.Unlock()
	if o.errors == nil {
		if require {
			outcome := &Outcome{}
			o.errors = map[string][]error{key: {outcome}}
			return outcome
		}
		return nil
	}
	keyErrors, found := o.errors[key]
	if found {
		for _, err := range keyErrors {
			if vr, ok := err.(*Outcome); ok { //nolint:errorlint // a wrapped Outcome stays an ordinary error to keep its message
				return vr
			}
		}
	}
	if require {
		outcome := &Outcome{}
		o.errors[key] = append(keyErrors, outcome)
		return outcome
	}
	return nil
}

func (o *Outcome) parsePath(
	path string,
	require bool,
) (parent *Outcome, key string) {
	parent = o
	for parent != nil {
		if index, rest := o.parseIndexer(path); index != "" {
			if rest == "" {
				return parent, index
			}
			parent, path = parent.childPath(index, require), rest
		} else {
			dot := strings.IndexRune(path, '.')
			open := strings.IndexRune(path, '[')
			if dot > 0 || open > 0 {
				var rest string
				if dot > 0 && (open < 0 || dot < open) {
					rest, path = path[(dot+1):], path[0:dot]
				} else {
					rest, path = path[open:], path[0:open]
				}
				if rest == "" {
					return parent, path
				}
				parent, path = parent.childPath(path, require), rest
			} else {
				return parent, path
			}
		}
	}
	return nil, path
}

func (o *Outcome) parseIndexer(
	path string,
) (index, rest string) {
	start := strings.IndexRune(path, '[')
	if start != 0 {
		return "", path
	}
	end := strings.IndexRune(path, ']')
	if end <= start {
		panic("invalid property indexer")
	}
	index = path[1:end]
	if index == "" {
		panic("missing property index")
	}
	return index, strings.Trim(path[end+1:], ".")
}
