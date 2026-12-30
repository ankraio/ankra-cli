// Package jsonyaml converts JSON observations and response documents for YAML output.
package jsonyaml

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"

	"gopkg.in/yaml.v3"
)

// Node converts a JSON document to a YAML node tree in block
// style. It walks the JSON tokens rather than decoding into Go maps, so the
// platform's key order is kept, and numbers keep their literal: a JSON
// integer above 2^53 is not respelled as a float.
func Node(document []byte) (*yaml.Node, error) {
	decoder := json.NewDecoder(bytes.NewReader(document))
	decoder.UseNumber()
	node, err := readNode(decoder)
	if err != nil {
		return nil, err
	}
	if _, trailingError := decoder.Token(); !errors.Is(trailingError, io.EOF) {
		return nil, errors.New("trailing data after the JSON document")
	}
	return node, nil
}

func readNode(decoder *json.Decoder) (*yaml.Node, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	switch typed := token.(type) {
	case json.Delim:
		switch typed {
		case '{':
			mapping := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			for decoder.More() {
				keyToken, keyError := decoder.Token()
				if keyError != nil {
					return nil, keyError
				}
				key, isString := keyToken.(string)
				if !isString {
					return nil, fmt.Errorf("object key %v is not a string", keyToken)
				}
				value, valueError := readNode(decoder)
				if valueError != nil {
					return nil, valueError
				}
				mapping.Content = append(mapping.Content, stringNode(key), value)
			}
			if _, closeError := decoder.Token(); closeError != nil {
				return nil, closeError
			}
			return mapping, nil
		case '[':
			sequence := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
			for decoder.More() {
				item, itemError := readNode(decoder)
				if itemError != nil {
					return nil, itemError
				}
				sequence.Content = append(sequence.Content, item)
			}
			if _, closeError := decoder.Token(); closeError != nil {
				return nil, closeError
			}
			return sequence, nil
		default:
			return nil, fmt.Errorf("unexpected JSON delimiter %q", typed)
		}
	case string:
		// stringNode's !!str tag makes the encoder quote a value that
		// would otherwise read back as another type ("true", "12", "").
		return stringNode(typed), nil
	case json.Number:
		// No tag: the plain literal resolves to the number it spells, and
		// a tag would print as "!!int" on an integer too large for int64.
		return &yaml.Node{Kind: yaml.ScalarNode, Value: typed.String()}, nil
	case bool:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(typed)}, nil
	case nil:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}, nil
	default:
		return nil, fmt.Errorf("unexpected JSON token %v", token)
	}
}

func stringNode(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}
