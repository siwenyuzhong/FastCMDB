package handlers

import (
	"encoding/json"
	"net/http"
)

// writeJSON writes v as a JSON response with the given status code.
func writeJSON(w http.ResponseWriter, code int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

// acquireSSE/releaseSSE limit the number of concurrent SSE streams.
var sseSemaphore = make(chan struct{}, 500)

func acquireSSE() bool {
	select {
	case sseSemaphore <- struct{}{}:
		return true
	default:
		return false
	}
}

func releaseSSE() {
	<-sseSemaphore
}
