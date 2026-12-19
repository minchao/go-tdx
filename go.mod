module github.com/minchao/go-tdx

go 1.26.0

toolchain go1.27.5

// v0.0.1-v0.15.0 are go-ptx releases, tagged before the module was renamed:
// their module path is github.com/minchao/go-ptx.
retract [v0.0.1, v0.15.0]

require (
	github.com/oapi-codegen/runtime v1.10.0
	golang.org/x/oauth2 v0.38.0
)

require (
	github.com/apapsch/go-jsonmerge/v2 v2.0.0 // indirect
	github.com/google/uuid v1.6.0 // indirect
)
