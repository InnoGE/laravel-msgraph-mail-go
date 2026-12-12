# Contributing

Contributions are welcome and will be fully credited.

## Pull Requests

- **Add tests**: your change should come with a test that pins its behavior. Use the HTTP fake, no test may reach Microsoft.
- **Keep the checks green**: `gofmt -l .` must print nothing, and `go vet ./...`, `go mod tidy -diff` and `go test -race ./...` must pass.
- **Document behavior**: update `README.md` when your change affects how the package is used.
- **One feature per PR**: smaller pull requests are reviewed and merged faster.

## Reporting Issues

Please include the package, Go and Laravel Go versions plus the exact error output. For anything security-related, follow the [security policy](SECURITY.md) instead of opening a public issue.
