package jmespath_test

import (
	"fmt"

	"github.com/bowerbird-si/laravel-go-jmespath"
)

// The quick start: the README shows this example, and CI runs it.
func Example() {
	fmt.Println(jmespath.Version != "")
	// Output: true
}
