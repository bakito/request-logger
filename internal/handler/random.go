package handler

import (
	"fmt"
	"math"
	"math/rand/v2"
	"net/http"
	"strconv"
	"time"

	"github.com/gorilla/mux"

	"github.com/bakito/request-logger/internal/common"
)

// maxSleep is the maximum number of milliseconds that fit into a time.Duration.
const maxSleep = math.MaxInt64 / int64(time.Millisecond)

// RandomCode return a random response code.
func RandomCode(w http.ResponseWriter, r *http.Request) {
	code, _ := strconv.Atoi(mux.Vars(r)["code"])
	perc, _ := strconv.ParseFloat(mux.Vars(r)["perc"], 64)

	// Float64 is in [0,1): 0 never and 1 always returns the code
	// #nosec G404 not security relevant
	if rand.Float64() < perc {
		w.WriteHeader(code)
	} else {
		code = http.StatusOK
	}

	fmt.Printf("%v: %v Code: %v\n", common.HeaderReqNo, w.Header().Get(common.HeaderReqNo), code)
}

// RandomSleep sleep randomly, up to the requested number of milliseconds.
func RandomSleep(w http.ResponseWriter, r *http.Request) {
	sleep, err := strconv.ParseInt(mux.Vars(r)["sleep"], 10, 64)
	if err != nil || sleep < 0 || sleep > maxSleep {
		http.Error(w, "invalid sleep duration", http.StatusBadRequest)
		return
	}

	// #nosec G404 not security relevant
	random := rand.Int64N(sleep + 1)
	reqNo := w.Header().Get(common.HeaderReqNo)
	fmt.Printf("%v: %v Sleep: %dms\n", common.HeaderReqNo, reqNo, random)

	timer := time.NewTimer(time.Duration(random) * time.Millisecond)
	defer timer.Stop()
	select {
	case <-timer.C:
		fmt.Printf("%v: %v Sleep: done\n", common.HeaderReqNo, reqNo)
	case <-r.Context().Done():
		fmt.Printf("%v: %v Sleep: canceled by client\n", common.HeaderReqNo, reqNo)
	}
}
