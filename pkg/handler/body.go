package handler

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
)

const (
	headerLogBodyLength = "Log-Body-Length"
	headerBodyAsString  = "Log-Body-As-String"
)

// LogBody log the body.
func LogBody(logAsString bool) func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		length := r.Header.Get(headerLogBodyLength) == "true"
		// do not assign to logAsString, it is shared by all requests
		asString := logAsString || r.Header.Get(headerBodyAsString) == "true"
		writeBodyLog(w, r, length, asString, 0)
	}
}

// writeBodyLog logs the body line by line and answers with the given code, or the default if it is 0.
func writeBodyLog(w http.ResponseWriter, r *http.Request, length, logAsString bool, code int) {
	body, err := io.ReadAll(r.Body)
	defer func() { _ = r.Body.Close() }()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", r.Header.Get("Content-Type"))
	if code != 0 {
		w.WriteHeader(code)
	}

	first := true
	for line := range bytes.Lines(body) {
		if l, ok := bytes.CutSuffix(line, []byte("\n")); ok {
			line = bytes.TrimSuffix(l, []byte("\r"))
		}

		switch {
		case !length:
			fmt.Println(asString(line, logAsString))
		case first:
			fmt.Printf("%10d | %v\n", len(body), asString(line, logAsString))
		default:
			fmt.Printf("           | %v\n", asString(line, logAsString))
		}
		first = false
	}
}

func asString(data []byte, asString bool) any {
	if asString {
		return string(data)
	}
	return data
}
