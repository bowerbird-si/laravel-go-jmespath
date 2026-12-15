package jmespath_test

import (
	"fmt"

	"github.com/bowerbird-si/laravel-go-jmespath"
)

// The quick start: the README shows this example, and CI runs it.
func Example() {
	data := map[string]any{
		"foo": map[string]any{
			"bar": map[string]any{"baz": 1},
			"bam": map[string]any{"baz": 2},
			"boo": map[string]any{"baz": 3},
		},
	}

	result, err := jmespath.Search("sort(foo.*.baz)", data)
	if err != nil {
		panic(err)
	}
	fmt.Println(result)
	// Output: [1 2 3]
}

func ExampleSearch() {
	products := []map[string]string{{"name": "pencil"}, {"name": "paper"}}
	names, err := jmespath.Search("[*].name", products)
	fmt.Println(names, err)
	// Output: [pencil paper] <nil>
}

func ExampleCompile() {
	expr, err := jmespath.Compile("length(items)")
	if err != nil {
		panic(err)
	}
	for _, items := range [][]int{{1}, {1, 2, 3}} {
		result, err := expr.Search(map[string][]int{"items": items})
		fmt.Println(result, err)
	}
	// Output:
	// 1 <nil>
	// 3 <nil>
}

func ExampleRuntime() {
	runtime, err := jmespath.NewRuntime(jmespath.WithCacheSize(8))
	if err != nil {
		panic(err)
	}
	result, err := runtime.SearchJSON("sort(@)", []byte("[3,1,2]"))
	fmt.Println(result, err)
	fmt.Println(runtime.CacheLen())
	// Output:
	// [1 2 3] <nil>
	// 1
}
