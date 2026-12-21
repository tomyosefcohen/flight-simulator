package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
)

// maxBodyBytes bounds a request body; it comfortably fits maxWaypoints waypoints.
const maxBodyBytes = 256 << 10

var (
	// errBodyTooLarge is returned by decodeStrictJSON for a body over maxBodyBytes.
	errBodyTooLarge = fmt.Errorf("body: must be at most %d bytes", maxBodyBytes)
	// errEmptyBody is returned by decodeStrictJSON for a body with no JSON value.
	errEmptyBody = errors.New("body: must not be empty")
)

// decodeStrictJSON decodes the request body into dst, which must be exactly
// one JSON value with no fields that dst does not declare.
func decodeStrictJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()

	if err := dec.Decode(dst); err != nil {
		return describeDecodeError(err)
	}
	if err := dec.Decode(new(json.RawMessage)); err != io.EOF {
		if tooLarge(err) {
			return errBodyTooLarge
		}
		return errors.New("body: must contain a single JSON value")
	}
	return nil
}

// describeDecodeError turns a decoding error into a message for the client.
func describeDecodeError(err error) error {
	var syntaxErr *json.SyntaxError
	var typeErr *json.UnmarshalTypeError
	switch {
	case tooLarge(err):
		return errBodyTooLarge
	case errors.Is(err, io.EOF):
		return errEmptyBody
	case errors.Is(err, io.ErrUnexpectedEOF):
		return errors.New("body: malformed JSON: unexpected end")
	case errors.As(err, &syntaxErr):
		return fmt.Errorf("body: malformed JSON at byte %d", syntaxErr.Offset)
	case errors.As(err, &typeErr) && typeErr.Field != "":
		return fmt.Errorf("%s: must be a JSON %s", fieldPath(typeErr.Field), expectedJSONType(typeErr.Type.Kind()))
	case errors.As(err, &typeErr):
		return errors.New("body: must be a JSON object")
	default:
		// The remaining decoder error is an unknown field: `json: unknown field "x"`.
		return errors.New("body: " + strings.TrimPrefix(err.Error(), "json: "))
	}
}

// fieldPath rewrites the decoder's field path, such as "waypoints.2.lat", in
// the form the validation messages use: "waypoints[2].lat".
func fieldPath(decoderPath string) string {
	var path strings.Builder
	for i, part := range strings.Split(decoderPath, ".") {
		switch {
		case isIndex(part):
			path.WriteString("[" + part + "]")
		case i > 0:
			path.WriteString("." + part)
		default:
			path.WriteString(part)
		}
	}
	return path.String()
}

func isIndex(part string) bool {
	return part != "" && strings.Trim(part, "0123456789") == ""
}

func tooLarge(err error) bool {
	var maxBytesErr *http.MaxBytesError
	return errors.As(err, &maxBytesErr)
}

// expectedJSONType names the JSON type that a Go kind is decoded from.
func expectedJSONType(kind reflect.Kind) string {
	switch kind {
	case reflect.Float64:
		return "number"
	case reflect.Bool:
		return "boolean"
	case reflect.Slice:
		return "array"
	default:
		return "object"
	}
}
