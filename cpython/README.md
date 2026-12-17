# CPython binding

The `cpython` package embeds CPython in a Go program. It can create isolated
Python sub-interpreters and convert values between Go and Python.

```go
import "github.com/OpenPrinting/go-mfp/cpython"
```

## Requirements

- Go with cgo enabled
- A C compiler
- CPython development headers and the `python3` pkg-config package

On Debian or Ubuntu, install them with:

```sh
sudo apt-get install golang gcc pkg-config python3-dev
```

The package uses `python3` to locate the CPython shared library at runtime. Set
`MFP_PYTHON` to another Python executable when it should be used instead.

## Quick start

```go
package main

import (
	"fmt"
	"log"

	"github.com/OpenPrinting/go-mfp/cpython"
)

func main() {
	py, err := cpython.NewPython()
	if err != nil {
		log.Fatal(err)
	}
	defer py.Close()

	result := py.Eval("1 + 2")
	if err := result.Err(); err != nil {
		log.Fatal(err)
	}

	value, err := result.Int()
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(value) // 3
}
```

`Eval` returns an `Object`; Python exceptions are carried by that object and can
be checked with `Err` or when converting it to a Go value. Close each interpreter
when it is no longer needed. Objects are released automatically by Go's garbage
collector; call `Invalidate` to release one earlier if needed.

See the Go documentation for the `cpython` package and its `Python` and `Object`
types for the complete API.

## Go callbacks

Inside `main` from the quick start, `Python.NewObject` can wrap a Go function
as a Python-callable object. Save it to the Python global namespace, then call
it from Python:

```go
greet := py.NewObject(func(name string) string {
	return "Hello, " + name
})
if err := greet.Save("greet"); err != nil {
	log.Fatal(err)
}

result := py.Eval(`greet("Ada")`)
if err := result.Err(); err != nil {
	log.Fatal(err)
}
message, err := result.Unicode()
if err != nil {
	log.Fatal(err)
}
fmt.Println(message) // Hello, Ada
```

Callback parameters are positional and may use `bool`, signed or unsigned
integers, `float32` or `float64`, `complex64` or `complex128`, `string`, slices,
fixed arrays, maps, or `*Object`. Python lists and tuples can be converted to
slices or fixed arrays, and dictionaries can be converted to maps when their
keys and values use supported types. Nested containers are supported too; a
Python byte string can be passed to a byte slice or fixed byte array. The
argument count, container shape, and Python value types must match the Go
function signature; conversion errors become Python exceptions. A callback can
return nothing (Python `None`), one value supported by `NewObject`, or a value
and an `error`. Returning a non-nil error raises a Python exception.

## Tests and fuzzing

From the repository root, run the package tests with:

```sh
go test ./cpython
```

To run one fuzz target, pass its name and a duration, for example:

```sh
go test ./cpython -fuzz=FuzzObjectRoundTripString -fuzztime=30s
```

Use a target name from the `Fuzz...` functions in `cpython/*_fuzz_test.go`.
When a target finds a failure, Go writes the reproducing input under
`cpython/testdata/fuzz`; review and include useful regression cases with a fix.

<!-- vim:ts=8:sw=4:et:textwidth=72
-->
