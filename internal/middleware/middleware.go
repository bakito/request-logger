package middleware

import (
	"bytes"
	"fmt"
	"log"
	"net/http"
	"sync"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"

	"github.com/bakito/request-logger/internal/common"
)

const (
	headerTotalReqRows   = "Total-Request-Rows"
	headerCurrentReqRows = "Current-Request-Rows"

	// maxPaths and maxPathLength limit the memory used by the metrics.
	maxPaths      = 1000
	maxPathLength = 256
	// otherPaths is the label of all paths over the limits, it can not collide as paths start with a slash.
	otherPaths = "other"
)

var (
	reqRowCount = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "request_logger_request_body_row_count_total",
		Help: "The total count rows in request body for a path",
	}, []string{"path"})
	currCount = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "request_logger_request_count_total",
		Help: "The count of requests by path",
	}, []string{"path"})
	requestPaths = pathLabels{known: map[string]struct{}{}}
)

// pathLabels limits the number of distinct path labels.
type pathLabels struct {
	mu    sync.Mutex
	known map[string]struct{}
}

// label returns the path of the request without the query, or otherPaths if a limit is exceeded.
func (p *pathLabels) label(r *http.Request) string {
	path := r.URL.EscapedPath()
	if len(path) > maxPathLength {
		return otherPaths
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.known[path]; !ok {
		if len(p.known) >= maxPaths {
			return otherPaths
		}
		p.known[path] = struct{}{}
	}
	return path
}

func init() {
	prometheus.MustRegister(currCount, reqRowCount)
}

// CountRequests count the number of requests per path.
func CountRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count := inc(currCount, r)
		w.Header().Set(common.HeaderReqNo, fmt.Sprintf("%v", count))
		next.ServeHTTP(w, r)
	})
}

// LogRequest logging middleware.
func LogRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// #nosec G706 the purpose is to log the unmodified request
		log.Printf("%s: %s\n%s\n", common.HeaderReqNo, w.Header().Get(common.HeaderReqNo), common.DumpRequest(r))
		next.ServeHTTP(w, r)
	})
}

// CountReqRows row counting middleware.
func CountReqRows(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lines := countRows(common.GetBody(r))

		allLines := add(reqRowCount, r, lines)
		w.Header().Set(headerTotalReqRows, fmt.Sprintf("%v", allLines))
		w.Header().Set(headerCurrentReqRows, fmt.Sprintf("%v", lines))

		next.ServeHTTP(w, r)
	})
}

// countRows count the rows of the body, a trailing newline does not start a new row.
func countRows(body []byte) float64 {
	rows := bytes.Count(body, []byte{'\n'})
	if len(body) > 0 && body[len(body)-1] != '\n' {
		rows++
	}
	return float64(rows)
}

func inc(cVec *prometheus.CounterVec, r *http.Request) float64 {
	return add(cVec, r, 1)
}

func add(cVec *prometheus.CounterVec, r *http.Request, value float64) float64 {
	c := cVec.WithLabelValues(requestPaths.label(r))
	c.Add(value)
	pb := &dto.Metric{}
	_ = c.Write(pb)
	return pb.GetCounter().GetValue()
}
