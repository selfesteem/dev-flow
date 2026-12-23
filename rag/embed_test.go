package rag

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

func TestOpenAIEmbedderRequest(t *testing.T) {
	for _, suffix := range []string{"", "/"} {
		var gotPath, gotAuth string
		var gotBody struct {
			Model string   `json:"model"`
			Input []string `json:"input"`
		}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
			json.NewDecoder(r.Body).Decode(&gotBody)
			w.Write([]byte(`{"data":[{"embedding":[0,2],"index":1},{"embedding":[1,0],"index":0}]}`))
		}))
		e := &OpenAIEmbedder{BaseURL: srv.URL + suffix, ModelName: "m", APIKey: "k"}
		vecs, err := e.Embed(context.Background(), []string{"a", "b"})
		srv.Close()
		if err != nil {
			t.Fatal(err)
		}
		if gotPath != "/embeddings" || gotAuth != "Bearer k" || gotBody.Model != "m" || !reflect.DeepEqual(gotBody.Input, []string{"a", "b"}) {
			t.Fatalf("request: %q %q %+v", gotPath, gotAuth, gotBody)
		}
		if !reflect.DeepEqual(vecs, [][]float32{{1, 0}, {0, 2}}) {
			t.Fatalf("order: %v", vecs)
		}
	}
}

func TestOpenAIEmbedderNoAPIKeyNoHeader(t *testing.T) {
	var has bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, has = r.Header["Authorization"]
		w.Write([]byte(`{"data":[{"embedding":[1],"index":0}]}`))
	}))
	defer srv.Close()
	e := &OpenAIEmbedder{BaseURL: srv.URL, ModelName: "m"}
	if _, err := e.Embed(context.Background(), []string{"a"}); err != nil {
		t.Fatal(err)
	}
	if has {
		t.Fatal("Authorization header must be absent")
	}
}

func TestOpenAIEmbedderTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		w.Write([]byte(`{"data":[{"embedding":[1],"index":0}]}`))
	}))
	defer srv.Close()
	e := &OpenAIEmbedder{BaseURL: srv.URL, ModelName: "m", Timeout: 50 * time.Millisecond}
	if _, err := e.Embed(context.Background(), []string{"a"}); err == nil {
		t.Fatal("want timeout error")
	}
}
