package handler

import (
	"fmt"
	"net/http"

	"github.com/bakito/request-logger/internal/common"
)

// Echo the request.
func Echo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain")
	// #nosec G705 the content type is text/plain
	_, err := fmt.Fprint(w, common.DumpRequest(r))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
}
