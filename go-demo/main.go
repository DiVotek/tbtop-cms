// The demo host of the Go port of tbtop/cms: the stock blocks, the golden
// host's page type and layout, and the golden replay tests.
package main

import (
	laravel "go.laravel.com"

	"demo/bootstrap"
)

func main() {
	laravel.Run(bootstrap.Options())
}
