// Package fmt holds the errors that fmt.Errorf returns. Its name, and those
// of its types and fields, are what %T, %#v and package reflect show for
// them, so they are the ones package fmt has.
package fmt

type wrapError struct {
	msg string
	err error
}

type wrapErrors struct {
	msg  string
	errs []error
}

// Wrap returns an error with the text msg that wraps err, for one %w verb.
func Wrap(msg string, err error) error { return &wrapError{msg, err} }

// WrapAll is Wrap for several %w verbs.
func WrapAll(msg string, errs []error) error { return &wrapErrors{msg, errs} }

func (e *wrapError) Error() string    { return e.msg }
func (e *wrapError) Unwrap() error    { return e.err }
func (e *wrapErrors) Error() string   { return e.msg }
func (e *wrapErrors) Unwrap() []error { return e.errs }
