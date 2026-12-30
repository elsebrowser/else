module github.com/elsebrowser/else

go 1.27.5

// Scratch Go code in tmp stays out of ./...
ignore ./tmp

require (
	github.com/andybalholm/brotli v1.3.0
	github.com/coalaura/fonts v0.4.1
	github.com/yuin/goldmark v1.8.8
	golang.org/x/image v0.49.0
	golang.org/x/net v0.65.0
	golang.org/x/text v0.45.0
)

require golang.org/x/sys v0.51.0 // indirect
