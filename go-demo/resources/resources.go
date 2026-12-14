package resources

import (
	"embed"
	"io/fs"
)

//go:embed views
var files embed.FS

// Views are the application's templates.
var Views, _ = fs.Sub(files, "views")
