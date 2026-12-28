package web

import (
	"net/http"
	"sync/atomic"
)

// Reloadable serves the handler most recently stored in it. M27 uses it to
// apply a changed permalink structure without a restart: the watcher builds the
// new handler, then Swap makes it current. A request loads the handler once, so
// one that began on the previous handler finishes on it and a response never
// mixes two structures.
type Reloadable struct{ h atomic.Pointer[http.Handler] }

// NewReloadable returns a Reloadable that serves h until the first Swap.
func NewReloadable(h http.Handler) *Reloadable {
	r := &Reloadable{}
	r.Swap(h)
	return r
}

// ServeHTTP serves req with the current handler.
func (r *Reloadable) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	(*r.h.Load()).ServeHTTP(w, req)
}

// Swap makes h the handler for requests that start after it returns.
func (r *Reloadable) Swap(h http.Handler) {
	r.h.Store(&h)
}
