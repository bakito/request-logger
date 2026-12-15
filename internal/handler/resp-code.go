package handler

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/gorilla/mux"

	"github.com/bakito/request-logger/internal/common"
)

// ResponseCode  return the provided resp code.
func ResponseCode(w http.ResponseWriter, r *http.Request) {
	code, err := strconv.Atoi(mux.Vars(r)["code"])
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(code)
	fmt.Printf("%v: %v Code: %v\n", common.HeaderReqNo, w.Header().Get(common.HeaderReqNo), code)
}
