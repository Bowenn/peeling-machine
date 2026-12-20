package har

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// ErrTooManyEntries is returned by ReadEntries when log.entries has more
// entries than allowed.
var ErrTooManyEntries = errors.New("too many entries")

// ReadEntries reads one HAR file (one JSON value) from dec and calls fn for
// each of its log.entries in order. Entries are decoded one at a time, so a
// file is never held decoded in memory as a whole: decoding a large array of
// tiny entries at once costs far more than the file's size. Past max
// entries it stops with ErrTooManyEntries before decoding the next one.
// Other fields of the file are skipped. Field names match case-insensitively,
// as they would decoding into File.
func ReadEntries(dec *json.Decoder, max int, fn func(i int, e *Entry)) error {
	found := false
	err := readObject(dec, "the file", func(key string) error {
		if !strings.EqualFold(key, "log") {
			return skipValue(dec)
		}
		return readObject(dec, `"log"`, func(key string) error {
			if !strings.EqualFold(key, "entries") {
				return skipValue(dec)
			}
			if found {
				return errors.New(`more than one "log.entries"`)
			}
			ok, err := readArray(dec, max, fn)
			found = ok
			return err
		})
	})
	if err != nil {
		return err
	}
	if !found {
		return errors.New(`no "log.entries"`)
	}
	return nil
}

// readObject reads a JSON object, calling fn with each key while dec is
// positioned at its value (fn must read the value).
func readObject(dec *json.Decoder, what string, fn func(key string) error) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if tok != json.Delim('{') {
		return fmt.Errorf("%s is not an object", what)
	}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		key, _ := tok.(string) // object keys are always strings
		if err := fn(key); err != nil {
			return err
		}
	}
	_, err = dec.Token() // '}'
	return err
}

// readArray reads log.entries; ok is false when it is null.
func readArray(dec *json.Decoder, max int, fn func(i int, e *Entry)) (ok bool, err error) {
	tok, err := dec.Token()
	if err != nil {
		return false, err
	}
	if tok == nil {
		return false, nil
	}
	if tok != json.Delim('[') {
		return false, errors.New(`"log.entries" is not an array`)
	}
	for i := 0; dec.More(); i++ {
		if i >= max {
			return true, ErrTooManyEntries
		}
		var e Entry
		if err := dec.Decode(&e); err != nil {
			return true, fmt.Errorf("entry %d: %w", i, err)
		}
		fn(i, &e)
	}
	_, err = dec.Token() // ']'
	return true, err
}

func skipValue(dec *json.Decoder) error {
	var v json.RawMessage
	return dec.Decode(&v)
}
