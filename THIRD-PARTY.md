# Third-party components

Reel's engine is a static Go binary for linux/amd64. This file maps every
third-party Go module in the engine's build graph, plus the Go standard
library, to its version, license, and the original license text shipped under
`licenses/`.

Toolchain: Go 1.27.4, `CGO_ENABLED=0`, `GOOS=linux`, `GOARCH=amd64`.

Reel's own code is MIT, see `LICENSE`.

| Component | Version | License | License files |
| --- | --- | --- | --- |
| Go standard library | 1.27.4 | BSD-3-Clause | [LICENSE](licenses/go/LICENSE) |
| `github.com/spf13/cobra` | 1.10.2 | Apache-2.0 | [LICENSE.txt](licenses/cobra/LICENSE.txt) |
| `github.com/spf13/pflag` | 1.0.9 | BSD-3-Clause | [LICENSE](licenses/pflag/LICENSE) |
| `github.com/inconshreveable/mousetrap` | 1.1.0 | Apache-2.0 | [LICENSE](licenses/mousetrap/LICENSE) |
| `golang.org/x/sys` | 0.27.0 | BSD-3-Clause | [LICENSE](licenses/x-sys/LICENSE) |

The Go linker includes only the packages the engine imports. The notices above
cover the modules those packages come from, including build-time-only modules
recorded in `go.sum`.
