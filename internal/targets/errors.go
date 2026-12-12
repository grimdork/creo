package targets

const (
	errGoModInit    = "go mod init: %w: %s"
	errCargoInit    = "cargo init: %w: %s"
	errUnknownLang  = "%s: unknown language %q"
	errCreating     = "creating %s: %w"
	errGofmt        = "gofmt: %w: %s"
	errGoImports    = "goimports: %w: %s"
	errGoModTidy    = "go mod tidy: %w: %s"
	errRemovingCreo = "removing .creo: %w"
)
