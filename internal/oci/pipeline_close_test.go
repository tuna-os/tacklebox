package oci

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// A fetch still in flight when Unpack fails delivers an open body later; the
// pipeline must close it (#619).
func TestUnpackClosesLateBodies(t *testing.T) {
	release := make(chan struct{})
	late := []*completionBody{completionNewBody(nil, 0, false), completionNewBody(nil, 0, false)}
	c := &Client{Base: "https://fixture.invalid", FetchAhead: 2, HTTP: &http.Client{Transport: completionTransport(func(r *http.Request) (*http.Response, error) {
		status, body := http.StatusOK, io.ReadCloser(io.NopCloser(strings.NewReader(`{"token":"fixture"}`)))
		switch {
		case strings.HasSuffix(r.URL.Path, "/layer0"):
			status = http.StatusInternalServerError
		case strings.HasSuffix(r.URL.Path, "/layer1"):
			<-release
			body = late[0]
		case strings.HasSuffix(r.URL.Path, "/layer2"):
			<-release
			body = late[1]
		}
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: body, Request: r}, nil
	})}}
	m := &Manifest{Layers: []Descriptor{{Digest: "layer0"}, {Digest: "layer1"}, {Digest: "layer2"}}}

	returned := make(chan error, 1)
	go func() {
		_, err := c.Unpack(Ref{Repo: "fixture/image"}, m, &MemStore{}, nil)
		returned <- err
	}()
	select {
	case err := <-returned:
		if err == nil || !strings.Contains(err.Error(), "HTTP 500") {
			t.Fatalf("Unpack error = %v, want HTTP 500", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Unpack waited for held-back fetches")
	}
	close(release)
	for _, b := range late {
		completionWaitClosed(t, b)
	}

	// close twice, with one fetch delivered and one still in flight.
	hold := make(chan struct{})
	bodies := []*completionBody{completionNewBody(nil, 0, false), completionNewBody(nil, 0, false)}
	p := newLayerPipeline(2, 2, func(i int) (io.ReadCloser, error) {
		if i == 1 {
			<-hold
		}
		return bodies[i], nil
	})
	closed := make(chan struct{})
	go func() {
		p.close()
		p.close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("close blocked")
	}
	close(hold)
	for _, b := range bodies {
		completionWaitClosed(t, b)
	}
}
