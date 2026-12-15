package jmespath

import (
	"errors"
	"fmt"
)

var (
	// ErrSyntax identifies invalid query syntax, as in JmesPath\SyntaxErrorException.
	ErrSyntax = errors.New("invalid JMESPath syntax")
	// ErrInvalidType identifies an unsupported value type or function argument type.
	ErrInvalidType = errors.New("invalid JMESPath type")
	// ErrInvalidArity identifies an incorrect number of function arguments.
	ErrInvalidArity = errors.New("invalid JMESPath arity")
	// ErrInvalidValue identifies invalid values such as a zero slice step.
	ErrInvalidValue = errors.New("invalid JMESPath value")
	// ErrUnknownFunction identifies a call to an unregistered function.
	ErrUnknownFunction = errors.New("unknown JMESPath function")
	// ErrUndefinedVariable identifies a variable reference outside its scope.
	ErrUndefinedVariable = errors.New("undefined JMESPath variable")
	// ErrLimitExceeded matches every resource limit error.
	ErrLimitExceeded = errors.New("JMESPath resource limit exceeded")
	// ErrExpressionTooLong identifies a query exceeding the byte limit.
	ErrExpressionTooLong = limitKind("expression byte limit")
	// ErrTokenLimitExceeded identifies a query exceeding the token limit.
	ErrTokenLimitExceeded = limitKind("token limit")
	// ErrDepthLimitExceeded identifies excessive parser, evaluation, or data nesting.
	ErrDepthLimitExceeded = limitKind("depth limit")
	// ErrStepLimitExceeded identifies exhaustion of the evaluation work budget.
	ErrStepLimitExceeded = limitKind("step limit")
	// ErrOutputLimitExceeded identifies exhaustion of the output element or byte budget.
	ErrOutputLimitExceeded = limitKind("output limit")
	// ErrInputTooLarge identifies a JSON document exceeding the input byte limit.
	ErrInputTooLarge = limitKind("input byte limit")
)

func limitKind(label string) error { return fmt.Errorf("%s: %w", label, ErrLimitExceeded) }

// Error describes a query failure. PHP equivalent: JmesPath\SyntaxErrorException
// for syntax failures. For example, errors.As can recover the byte position.
type Error struct {
	// Kind is the category, such as ErrSyntax.
	Kind error
	// Message is a human-readable description.
	Message string
	// Position is a zero-based byte offset, or -1 when unavailable.
	Position int
	// Expression optionally records the query separately from the formatted error.
	Expression string
	// Cause optionally records the underlying error.
	Cause error
}

// Error formats the category, position, and message without echoing the query.
func (e *Error) Error() string {
	message := "JMESPath error"
	if e.Kind != nil {
		message = e.Kind.Error()
	}
	if e.Position >= 0 {
		message = fmt.Sprintf("%s at byte %d", message, e.Position)
	}
	if e.Message != "" {
		message += ": " + e.Message
	}
	return message
}

// Unwrap returns the underlying cause, or the category when there is no cause.
func (e *Error) Unwrap() error {
	if e.Cause != nil {
		return e.Cause
	}
	return e.Kind
}

// Is reports whether target matches the category or any enclosing category.
func (e *Error) Is(target error) bool { return errors.Is(e.Kind, target) }

func fail(kind error, message string) *Error {
	return &Error{Kind: kind, Message: message, Position: -1}
}

func syntax(position int, message string) *Error {
	return &Error{Kind: ErrSyntax, Message: message, Position: position}
}
