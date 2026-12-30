module github.com/elsebrowser/else/internal/script/javascript

go 1.27.5

replace github.com/elsebrowser/else => ../../..

// The fork keeps Ekuma's upstream module path.
replace github.com/hajimehoshi/ekuma => github.com/elsebrowser/ekuma v0.6.0

require (
	github.com/elsebrowser/else v0.0.0
	github.com/hajimehoshi/ekuma v0.6.0
	golang.org/x/image v0.49.0
	golang.org/x/net v0.65.0
)

require (
	github.com/andybalholm/brotli v1.3.0 // indirect
	github.com/coalaura/fonts v0.4.1 // indirect
	github.com/ebitengine/purego v0.11.3 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/text v0.45.0 // indirect
)
