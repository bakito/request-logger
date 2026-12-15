package handler

import (
	"io"
	"net/http"
	"sync"
)

const (
	headerTrainReplay = "Train-Replay"
)

type replayResponse struct {
	contentType string
	body        []byte
}

var (
	replayMu        sync.RWMutex
	replayResponses = map[string]replayResponse{}
)

// Replay return the response trained for the request URI.
func Replay(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get(headerTrainReplay) == "true" {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		replayMu.Lock()
		replayResponses[r.RequestURI] = replayResponse{contentType: r.Header.Get("Content-Type"), body: body}
		replayMu.Unlock()
	}

	replayMu.RLock()
	resp, ok := replayResponses[r.RequestURI]
	replayMu.RUnlock()

	if ok {
		w.Header().Set("Content-Type", resp.contentType)
		_, _ = w.Write(resp.body)
	}
}
