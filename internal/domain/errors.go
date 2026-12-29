package domain

import (
	"errors"
	"fmt"
)

// Code is the stable reason of a failure, for programs.
type Code string

// The codes.
const (
	Invalid     Code = "invalid"
	NotFound    Code = "not_found"
	Denied      Code = "denied"
	Conflict    Code = "conflict"
	Database    Code = "database"
	Unreachable Code = "unreachable"
	Timeout     Code = "timeout"
	Busy        Code = "busy"
	Internal    Code = "internal"
)

// Error is a failure that can be shown to anyone: no secret, no address.
type Error struct {
	Code    Code
	Message string
}

// Error gives the message, which is safe to show.
func (e *Error) Error() string { return e.Message }

// Errorf makes an [Error].
func Errorf(code Code, format string, args ...any) error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// CodeOf is the code of err; one that is not ours is internal.
func CodeOf(err error) Code {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return Internal
}
