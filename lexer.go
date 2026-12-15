// Tokenization is ported from mtdowling/jmespath.php 2.11.0 (MIT).
package jmespath

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"
)

// TokenType identifies a lexical category. PHP equivalent: JmesPath\Lexer::T_*.
type TokenType string

const (
	// TokenDot is the dot token (PHP: JmesPath\Lexer::T_DOT).
	TokenDot TokenType = "dot"
	// TokenStar is the star token (PHP: JmesPath\Lexer::T_STAR).
	TokenStar TokenType = "star"
	// TokenComma is the comma token (PHP: JmesPath\Lexer::T_COMMA).
	TokenComma TokenType = "comma"
	// TokenColon is the colon token (PHP: JmesPath\Lexer::T_COLON).
	TokenColon TokenType = "colon"
	// TokenAssign is the assign token (PHP: JmesPath\Lexer::T_ASSIGN).
	TokenAssign TokenType = "assign"
	// TokenCurrent is the current token (PHP: JmesPath\Lexer::T_CURRENT).
	TokenCurrent TokenType = "current"
	// TokenExpRef is the expref token (PHP: JmesPath\Lexer::T_EXPREF).
	TokenExpRef TokenType = "expref"
	// TokenLParen is the lparen token (PHP: JmesPath\Lexer::T_LPAREN).
	TokenLParen TokenType = "lparen"
	// TokenRParen is the rparen token (PHP: JmesPath\Lexer::T_RPAREN).
	TokenRParen TokenType = "rparen"
	// TokenLBrace is the lbrace token (PHP: JmesPath\Lexer::T_LBRACE).
	TokenLBrace TokenType = "lbrace"
	// TokenRBrace is the rbrace token (PHP: JmesPath\Lexer::T_RBRACE).
	TokenRBrace TokenType = "rbrace"
	// TokenLBracket is the lbracket token (PHP: JmesPath\Lexer::T_LBRACKET).
	TokenLBracket TokenType = "lbracket"
	// TokenRBracket is the rbracket token (PHP: JmesPath\Lexer::T_RBRACKET).
	TokenRBracket TokenType = "rbracket"
	// TokenFlatten is the flatten token (PHP: JmesPath\Lexer::T_FLATTEN).
	TokenFlatten TokenType = "flatten"
	// TokenIdentifier is the identifier token (PHP: JmesPath\Lexer::T_IDENTIFIER).
	TokenIdentifier TokenType = "identifier"
	// TokenVariable is the variable token (PHP: JmesPath\Lexer::T_VARIABLE).
	TokenVariable TokenType = "variable"
	// TokenNumber is the number token (PHP: JmesPath\Lexer::T_NUMBER).
	TokenNumber TokenType = "number"
	// TokenQuotedIdentifier is the quoted_identifier token (PHP: JmesPath\Lexer::T_QUOTED_IDENTIFIER).
	TokenQuotedIdentifier TokenType = "quoted_identifier"
	// TokenUnknown is the unknown token (PHP: JmesPath\Lexer::T_UNKNOWN).
	TokenUnknown TokenType = "unknown"
	// TokenPipe is the pipe token (PHP: JmesPath\Lexer::T_PIPE).
	TokenPipe TokenType = "pipe"
	// TokenOr is the or token (PHP: JmesPath\Lexer::T_OR).
	TokenOr TokenType = "or"
	// TokenAnd is the and token (PHP: JmesPath\Lexer::T_AND).
	TokenAnd TokenType = "and"
	// TokenNot is the not token (PHP: JmesPath\Lexer::T_NOT).
	TokenNot TokenType = "not"
	// TokenFilter is the filter token (PHP: JmesPath\Lexer::T_FILTER).
	TokenFilter TokenType = "filter"
	// TokenLiteral is the literal token (PHP: JmesPath\Lexer::T_LITERAL).
	TokenLiteral TokenType = "literal"
	// TokenEOF is the eof token (PHP: JmesPath\Lexer::T_EOF).
	TokenEOF TokenType = "eof"
	// TokenComparator is the comparator token (PHP: JmesPath\Lexer::T_COMPARATOR).
	TokenComparator TokenType = "comparator"
)

// Token holds a lexical category, decoded value and zero-based byte offset.
// PHP equivalent: each array entry returned by JmesPath\Lexer::tokenize().
type Token struct {
	// Type identifies the token category.
	Type TokenType
	// Value holds its decoded value or punctuation spelling.
	Value any
	// Position is its byte offset in the query.
	Position int
}

// Tokenize returns the tokens of a query such as "items[*]", including EOF.
// PHP equivalent: JmesPath\Lexer::tokenize().
func Tokenize(expression string, opts ...CompileOption) ([]Token, error) {
	c, err := configure(configuration{limits: DefaultLimits()}, opts)
	if err != nil {
		return nil, err
	}
	return tokenize(expression, c.limits)
}

func identifierStart(ch byte) bool {
	return ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch == '_'
}

func digit(ch byte) bool { return ch >= '0' && ch <= '9' }

func identifierEnd(s string, i int) int {
	for i < len(s) && (identifierStart(s[i]) || digit(s[i])) {
		i++
	}
	return i
}

func validIdentifier(s string) bool {
	return len(s) > 0 && identifierStart(s[0]) && identifierEnd(s, 1) == len(s)
}

var punctuation = map[byte]TokenType{
	'.': TokenDot, '*': TokenStar, ',': TokenComma, ':': TokenColon,
	'@': TokenCurrent, '(': TokenLParen, ')': TokenRParen,
	'{': TokenLBrace, '}': TokenRBrace, '[': TokenLBracket, ']': TokenRBracket,
	'|': TokenPipe, '&': TokenExpRef, '!': TokenNot, '=': TokenAssign,
	'<': TokenComparator, '>': TokenComparator,
}

var compounds = map[string]TokenType{
	"[]": TokenFlatten, "[?": TokenFilter, "||": TokenOr, "&&": TokenAnd,
	"==": TokenComparator, "!=": TokenComparator, "<=": TokenComparator, ">=": TokenComparator,
}

func tokenize(source string, limits Limits) ([]Token, error) {
	if len(source) > limits.MaxExpressionBytes {
		return nil, fail(ErrExpressionTooLong, "query is too long")
	}
	tokens := make([]Token, 0, min(len(source), limits.MaxTokens, 32))
	for i := 0; i < len(source); {
		ch := source[i]
		start := i
		i++
		if ch == ' ' || ch == '\r' || ch == '\n' || ch == '\t' {
			continue
		}
		if len(tokens) == limits.MaxTokens-1 {
			return nil, fail(ErrTokenLimitExceeded, "too many query tokens")
		}
		token := Token{Type: TokenUnknown, Value: source[start:i], Position: start}
		switch {
		case identifierStart(ch):
			i = identifierEnd(source, i)
			token.Type, token.Value = TokenIdentifier, source[start:i]
		case ch == '$':
			if i < len(source) && identifierStart(source[i]) {
				i = identifierEnd(source, i+1)
				token.Type, token.Value = TokenVariable, source[start+1:i]
			}
		case ch == '-' || digit(ch):
			for i < len(source) && digit(source[i]) {
				i++
			}
			token.Value = source[start:i]
			if n, err := parseIndexNumber(source[start:i]); err == nil {
				token.Type, token.Value = TokenNumber, n
			}
		case ch == '\'' || ch == '"' || ch == '`':
			end, ok := closingDelimiter(source, i, ch)
			i = end
			if !ok {
				token.Value = source[start+1 : end]
			} else {
				raw := source[start+1 : end-1]
				t, value, err := literalToken(ch, raw, limits)
				if err != nil {
					return nil, err
				}
				token.Type, token.Value = t, value
			}
		default:
			if t, ok := punctuation[ch]; ok {
				token.Type = t
				if i < len(source) {
					if compound, ok := compounds[source[start:i+1]]; ok {
						i++
						token.Type, token.Value = compound, source[start:i]
					}
				}
			} else if ch >= utf8.RuneSelf {
				_, size := utf8.DecodeRuneInString(source[start:])
				i = start + size
				token.Value = source[start:i]
			}
		}
		tokens = append(tokens, token)
	}
	return append(tokens, Token{Type: TokenEOF, Position: len(source)}), nil
}

func parseIndexNumber(raw string) (int64, error) { return strconv.ParseInt(raw, 10, 64) }

func closingDelimiter(source string, i int, delimiter byte) (int, bool) {
	for i < len(source) {
		switch source[i] {
		case delimiter:
			return i + 1, true
		case '\\':
			i++
		}
		i++
	}
	return len(source), false
}

func literalToken(delimiter byte, raw string, limits Limits) (TokenType, any, error) {
	if !utf8.ValidString(raw) {
		return TokenUnknown, nil, nil
	}
	if delimiter == '\'' {
		return TokenLiteral, strings.ReplaceAll(raw, "\\'", "'"), nil
	}
	if delimiter == '"' {
		value, ok := quotedString(raw)
		if !ok {
			return TokenUnknown, nil, nil
		}
		return TokenQuotedIdentifier, value, nil
	}
	raw = strings.ReplaceAll(raw, "\\`", "`")
	value, err := decodeJSON(context.Background(), []byte(raw), limits.MaxDepth, limits.MaxInputElements)
	switch {
	case err == nil:
		return TokenLiteral, value, nil
	case errors.Is(err, ErrLimitExceeded):
		return TokenUnknown, nil, err
	case errors.Is(err, ErrSyntax):
		if fallback, ok := quotedString(raw); ok {
			return TokenLiteral, fallback, nil
		}
	}
	return TokenUnknown, nil, nil
}

func quotedString(raw string) (string, bool) {
	if !pairedSurrogates(raw) {
		return "", false
	}
	var value string
	err := json.Unmarshal([]byte(`"`+raw+`"`), &value)
	return value, err == nil
}

// JSON string decoding substitutes a replacement rune for an unpaired
// surrogate. Reject those escapes so a malformed identifier cannot select a
// field whose actual name contains that rune.
func pairedSurrogates(raw string) bool {
	for i := 0; i < len(raw); i++ {
		if raw[i] != '\\' || i+1 == len(raw) {
			continue
		}
		i++
		if raw[i] != 'u' || len(raw)-i < 5 {
			continue
		}
		unit, err := strconv.ParseUint(raw[i+1:i+5], 16, 16)
		if err != nil {
			return false
		}
		i += 4
		switch {
		case unit >= 0xDC00 && unit <= 0xDFFF:
			return false
		case unit >= 0xD800 && unit <= 0xDBFF:
			if len(raw)-i < 7 || raw[i+1:i+3] != "\\u" {
				return false
			}
			low, err := strconv.ParseUint(raw[i+3:i+7], 16, 16)
			if err != nil || low < 0xDC00 || low > 0xDFFF {
				return false
			}
			i += 6
		}
	}
	return true
}
