# Embedded runtime binaries

CI places the compiled `gossamer-runtime` binaries for each supported target
in this directory at release time:

- `gossamer-runtime-linux-x64`
- `gossamer-runtime-linux-arm64`
- `gossamer-runtime-windows-x64.exe`

These files must be present in the release tag of the Gossamer Go module so
`go get` consumers can embed and copy them during `build`.
