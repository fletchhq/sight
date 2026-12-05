module github.com/fletchhq/sight/examples/kitchensink

go 1.27

require (
	github.com/coder/websocket v1.8.15
	github.com/fletchhq/fletch v0.3.0
	github.com/fletchhq/fletch/auth v0.3.0
	github.com/fletchhq/fletch/auth/rbac v0.3.0
	github.com/fletchhq/fletch/crest v0.3.0
	github.com/fletchhq/fletch/images v0.3.0
	github.com/fletchhq/fletch/live v0.3.0
	github.com/fletchhq/fletch/nock v0.3.0
	github.com/fletchhq/fletch/nock/sqlite v0.3.0
	github.com/fletchhq/fletch/quiver v0.3.0
	github.com/fletchhq/fletch/router v0.3.0
	github.com/fletchhq/fletch/storage v0.3.0
	github.com/fletchhq/sight v0.1.0
)

require (
	github.com/aymerick/douceur v0.2.0 // indirect
	github.com/dustin/go-humanize v1.1.0 // indirect
	github.com/fletchhq/fletch/alpine v0.3.0 // indirect
	github.com/fletchhq/fletch/assets v0.3.0 // indirect
	github.com/fletchhq/fletch/audit v0.3.0 // indirect
	github.com/fletchhq/fletch/ax v0.3.0 // indirect
	github.com/fletchhq/fletch/cache v0.3.0 // indirect
	github.com/fletchhq/fletch/cli v0.3.0 // indirect
	github.com/fletchhq/fletch/config v0.3.0 // indirect
	github.com/fletchhq/fletch/data v0.3.0 // indirect
	github.com/fletchhq/fletch/httpengine v0.3.0 // indirect
	github.com/fletchhq/fletch/mail v0.3.0 // indirect
	github.com/fletchhq/fletch/pubsub v0.3.0 // indirect
	github.com/fletchhq/fletch/quiver/sqlite v0.3.0 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/gorilla/css v1.0.1 // indirect
	github.com/kr/pretty v0.3.0 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/microcosm-cc/bluemonday v1.0.27 // indirect
	github.com/ncruces/go-strftime v1.1.0 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	github.com/yuin/goldmark v1.8.7 // indirect
	golang.org/x/crypto v0.59.0 // indirect
	golang.org/x/image v0.48.0 // indirect
	golang.org/x/net v0.63.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	gopkg.in/check.v1 v1.0.0-20201130134442-10cb98267c6c // indirect
	gopkg.in/yaml.v3 v3.0.1 // indirect
	modernc.org/libc v1.80.1 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.12.1 // indirect
	modernc.org/sqlite v1.64.0 // indirect
)

replace github.com/fletchhq/sight => ../..
