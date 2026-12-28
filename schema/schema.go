package schema

import (
	"bytes"
	_ "embed"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

//go:embed audiobook-v1.schema.json
var data []byte
var compile = sync.OnceValues(func() (*jsonschema.Schema, error) {
	c := jsonschema.NewCompiler()
	v, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if err = c.AddResource("audiobook-v1.schema.json", v); err != nil {
		return nil, err
	}
	return c.Compile("audiobook-v1.schema.json")
})

func Validate(input []byte) error {
	s, err := compile()
	if err != nil {
		return err
	}
	v, err := jsonschema.UnmarshalJSON(bytes.NewReader(input))
	if err != nil {
		return err
	}
	return s.Validate(v)
}

//go:embed library-v1.schema.json
var libraryData []byte

var compileLibrary = sync.OnceValues(func() (*jsonschema.Schema, error) {
	c := jsonschema.NewCompiler()
	for name, raw := range map[string][]byte{"audiobook-v1.schema.json": data, "library-v1.schema.json": libraryData} {
		v, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		if err != nil {
			return nil, err
		}
		if err = c.AddResource(name, v); err != nil {
			return nil, err
		}
	}
	return c.Compile("library-v1.schema.json")
})

func ValidateLibrary(input []byte) error {
	s, err := compileLibrary()
	if err != nil {
		return err
	}
	v, err := jsonschema.UnmarshalJSON(bytes.NewReader(input))
	if err != nil {
		return err
	}
	return s.Validate(v)
}
