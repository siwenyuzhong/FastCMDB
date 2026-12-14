package sse

import (
	"encoding/json"
	"fmt"
	"net/http"
)

type Writer struct {
	w      http.ResponseWriter
	flusher http.Flusher
}

func New(w http.ResponseWriter) *Writer {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	f, ok := w.(http.Flusher)
	if !ok {
		f = &nopFlusher{}
	}
	return &Writer{w: w, flusher: f}
}

type nopFlusher struct{}

func (n *nopFlusher) Flush() {}

func (s *Writer) Send(event string, data interface{}) error {
	var payload string
	switch v := data.(type) {
	case string:
		payload = v
	default:
		b, _ := json.Marshal(v)
		payload = string(b)
	}
	_, err := fmt.Fprintf(s.w, "data: %s\n\n", payload)
	s.flusher.Flush()
	return err
}

func (s *Writer) SendJSON(data interface{}) error {
	b, _ := json.Marshal(data)
	_, err := fmt.Fprintf(s.w, "data: %s\n\n", string(b))
	s.flusher.Flush()
	return err
}

func (s *Writer) Done() {
	fmt.Fprintf(s.w, "data: {\"type\":\"done\"}\n\n")
	s.flusher.Flush()
}

func (s *Writer) Error(msg string) {
	fmt.Fprintf(s.w, `data: {"type":"error","error":"%s"}`+"\n\n", msg)
	s.flusher.Flush()
}
