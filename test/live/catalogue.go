package main

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"
)

func catalogue(w http.ResponseWriter, r *http.Request) {
	titles := map[string]string{"B000000001": "First", "B000000002": "Second", "B000000003": "Third"}
	name := "Alex Stone"
	author := map[string]string{"name": name, "asin": "B000000099"}
	photo := "http://127.0.0.1:8080/photo.jpg"
	id := strings.TrimPrefix(r.URL.Path, "/products/")
	var data any
	switch {
	case r.URL.Path == "/photo.jpg":
		http.ServeFile(w, r, "/input/cover.jpg")
		return
	case r.URL.Path == "/authors/B000000099":
		data = map[string]string{"asin": "B000000099", "name": name, "description": "A test author.", "image": photo}
	case r.URL.Path == "/products":
		data = map[string]any{"products": []any{}}
	case titles[id] != "":
		data = map[string]any{"product": map[string]any{"asin": id, "title": titles[id], "authors": []any{author}, "narrators": []any{map[string]string{"name": "Sam Bell"}}, "runtime_length_min": 3, "language": "en", "release_date": "2020-01-02", "publisher_name": "Test Press", "publisher_summary": "A generated book.", "product_images": map[string]string{"1200": photo}}}
	default:
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(data); err != nil {
		log.Print(err)
	}
}

func main() {
	server := &http.Server{Addr: ":8080", Handler: http.HandlerFunc(catalogue), ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(server.ListenAndServe())
}
