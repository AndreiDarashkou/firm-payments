package rest

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strconv"
	"strings"
)

// maxBodyBytes caps request bodies; larger requests get 413.
const maxBodyBytes = 1 << 20 // 1 MiB

// writeJSON encodes body as JSON with the given status code.
func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// The status line is already sent, so an encoding error can't change the response.
	_ = json.NewEncoder(w).Encode(body)
}

// decodeJSON reads a single JSON object into dst, rejecting unknown fields, trailing data and
// bodies over maxBodyBytes. Failures are returned as *requestError (400 or 413) with a message
// in API terms: JSON field paths and JSON types, never Go type names.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()

	if err := dec.Decode(dst); err != nil {
		return toRequestError(err)
	}
	if dec.Decode(&struct{}{}) != io.EOF {
		return &requestError{status: http.StatusBadRequest, message: "body must contain a single JSON object"}
	}
	return nil
}

// toRequestError translates an encoding/json error into a client-facing *requestError.
func toRequestError(err error) *requestError {
	var (
		tooLarge  *http.MaxBytesError
		typeErr   *json.UnmarshalTypeError
		syntaxErr *json.SyntaxError
	)
	switch {
	case errors.As(err, &tooLarge):
		return &requestError{status: http.StatusRequestEntityTooLarge, message: fmt.Sprintf("request body exceeds %d bytes", tooLarge.Limit)}
	case errors.As(err, &typeErr) && typeErr.Field == "":
		return &requestError{status: http.StatusBadRequest, message: "body must be a JSON object"}
	case errors.As(err, &typeErr):
		return &requestError{status: http.StatusBadRequest, message: "must be " + describeJSONType(typeErr.Type), field: toFieldPath(typeErr.Field)}
	case errors.As(err, &syntaxErr):
		return &requestError{status: http.StatusBadRequest, message: fmt.Sprintf("malformed JSON: %s (offset %d)", syntaxErr.Error(), syntaxErr.Offset)}
	case errors.Is(err, io.EOF):
		return &requestError{status: http.StatusBadRequest, message: "request body is empty"}
	case errors.Is(err, io.ErrUnexpectedEOF):
		return &requestError{status: http.StatusBadRequest, message: "malformed JSON: unexpected end of input"}
	}
	// DisallowUnknownFields reports a plain error: `json: unknown field "x"`.
	if name, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
		return &requestError{status: http.StatusBadRequest, message: "unknown field " + name}
	}
	return &requestError{status: http.StatusBadRequest, message: "malformed JSON"}
}

// describeJSONType names the JSON type a Go type is decoded from, with an article: "a string".
func describeJSONType(t reflect.Type) string {
	switch t.Kind() {
	case reflect.String:
		return "a string"
	case reflect.Bool:
		return "a boolean"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "an integer"
	case reflect.Float32, reflect.Float64:
		return "a number"
	case reflect.Slice, reflect.Array:
		return "an array"
	default:
		return "an object"
	}
}

// toFieldPath converts encoding/json's "payments.0.amount" into "payments[0].amount",
// the field notation used by validation errors.
func toFieldPath(jsonPath string) string {
	var b strings.Builder
	for i, part := range strings.Split(jsonPath, ".") {
		if _, err := strconv.Atoi(part); err == nil {
			b.WriteString("[" + part + "]")
			continue
		}
		if i > 0 {
			b.WriteByte('.')
		}
		b.WriteString(part)
	}
	return b.String()
}
