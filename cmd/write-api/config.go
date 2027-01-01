package main

import (
	"net/http"

	"github.com/easterthebunny/pubcommittee/internal/writeapi"
)

// wired is what a target's wire returns: the service dependencies, a hook to
// mount extra routes (the local stand-in provider), and the release of its
// connections.
type wired struct {
	Deps  writeapi.Deps
	Mount func(*http.ServeMux)
	Close func()
}
