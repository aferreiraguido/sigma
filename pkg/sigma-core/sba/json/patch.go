package json

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
)

// ApplyJSONPatch applies an RFC 6902 JSON Patch document to a JSON document.
// It supports objects, arrays, the root document and JSON Pointer escaping.
func ApplyJSONPatch(document []byte, patch JsonPatch) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(document))
	dec.UseNumber()
	var doc interface{}
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("json patch: decode document: %w", err)
	}

	for i, op := range patch {
		if err := applyPatchOperation(&doc, op); err != nil {
			return nil, fmt.Errorf("json patch: operation %d (%s %s): %w", i, op.Op, op.Path, err)
		}
	}

	return json.Marshal(doc)
}

// Patch is an alias for JsonPatch.
type Patch = JsonPatch

func applyPatchOperation(doc *interface{}, op JsonPatchOperation) error {
	switch op.Op {
	case "add":
		tokens, err := parseJSONPointer(op.Path)
		if err != nil {
			return err
		}
		return addValue(doc, tokens, op.Value)
	case "remove":
		tokens, err := parseJSONPointer(op.Path)
		if err != nil {
			return err
		}
		_, err = removeValue(doc, tokens)
		return err
	case "replace":
		tokens, err := parseJSONPointer(op.Path)
		if err != nil {
			return err
		}
		return replaceValue(doc, tokens, op.Value)
	case "move":
		from, err := parseJSONPointer(op.From)
		if err != nil {
			return err
		}
		to, err := parseJSONPointer(op.Path)
		if err != nil {
			return err
		}
		value, err := removeValue(doc, from)
		if err != nil {
			return err
		}
		return addValue(doc, to, value)
	case "copy":
		from, err := parseJSONPointer(op.From)
		if err != nil {
			return err
		}
		to, err := parseJSONPointer(op.Path)
		if err != nil {
			return err
		}
		value, err := getValue(*doc, from)
		if err != nil {
			return err
		}
		return addValue(doc, to, deepCopyValue(value))
	case "test":
		tokens, err := parseJSONPointer(op.Path)
		if err != nil {
			return err
		}
		value, err := getValue(*doc, tokens)
		if err != nil {
			return err
		}
		if !jsonEqual(value, op.Value) {
			return fmt.Errorf("test failed: expected %v, got %v", op.Value, value)
		}
		return nil
	default:
		return fmt.Errorf("unknown operation %q", op.Op)
	}
}

func parseJSONPointer(pointer string) ([]string, error) {
	if pointer == "" {
		return nil, nil
	}
	if !strings.HasPrefix(pointer, "/") {
		return nil, fmt.Errorf("invalid JSON pointer %q", pointer)
	}
	raw := strings.Split(pointer[1:], "/")
	tokens := make([]string, len(raw))
	for i, token := range raw {
		token = strings.ReplaceAll(token, "~1", "/")
		token = strings.ReplaceAll(token, "~0", "~")
		tokens[i] = token
	}
	return tokens, nil
}

func getValue(doc interface{}, tokens []string) (interface{}, error) {
	current := doc
	for _, token := range tokens {
		switch node := current.(type) {
		case map[string]interface{}:
			next, ok := node[token]
			if !ok {
				return nil, fmt.Errorf("path element %q not found", token)
			}
			current = next
		case []interface{}:
			idx, err := arrayIndex(token, len(node), false)
			if err != nil {
				return nil, err
			}
			current = node[idx]
		default:
			return nil, fmt.Errorf("cannot descend into %T at %q", current, token)
		}
	}
	return current, nil
}

func addValue(doc *interface{}, tokens []string, value interface{}) error {
	if len(tokens) == 0 {
		*doc = value
		return nil
	}
	parent, err := getValue(*doc, tokens[:len(tokens)-1])
	if err != nil {
		return err
	}
	last := tokens[len(tokens)-1]
	switch node := parent.(type) {
	case map[string]interface{}:
		node[last] = value
		return nil
	case []interface{}:
		idx, err := arrayIndex(last, len(node), true)
		if err != nil {
			return err
		}
		if idx == len(node) {
			node = append(node, value)
		} else {
			node = append(node[:idx], append([]interface{}{value}, node[idx:]...)...)
		}
		return replaceParent(doc, tokens[:len(tokens)-1], node)
	default:
		return fmt.Errorf("cannot add to %T", parent)
	}
}

func removeValue(doc *interface{}, tokens []string) (interface{}, error) {
	if len(tokens) == 0 {
		value := *doc
		*doc = nil
		return value, nil
	}
	parent, err := getValue(*doc, tokens[:len(tokens)-1])
	if err != nil {
		return nil, err
	}
	last := tokens[len(tokens)-1]
	switch node := parent.(type) {
	case map[string]interface{}:
		value, ok := node[last]
		if !ok {
			return nil, fmt.Errorf("path element %q not found", last)
		}
		delete(node, last)
		return value, nil
	case []interface{}:
		idx, err := arrayIndex(last, len(node), false)
		if err != nil {
			return nil, err
		}
		value := node[idx]
		node = append(node[:idx], node[idx+1:]...)
		if err := replaceParent(doc, tokens[:len(tokens)-1], node); err != nil {
			return nil, err
		}
		return value, nil
	default:
		return nil, fmt.Errorf("cannot remove from %T", parent)
	}
}

func replaceValue(doc *interface{}, tokens []string, value interface{}) error {
	if len(tokens) == 0 {
		*doc = value
		return nil
	}
	parent, err := getValue(*doc, tokens[:len(tokens)-1])
	if err != nil {
		return err
	}
	last := tokens[len(tokens)-1]
	switch node := parent.(type) {
	case map[string]interface{}:
		if _, ok := node[last]; !ok {
			return fmt.Errorf("path element %q not found", last)
		}
		node[last] = value
		return nil
	case []interface{}:
		idx, err := arrayIndex(last, len(node), false)
		if err != nil {
			return err
		}
		node[idx] = value
		return replaceParent(doc, tokens[:len(tokens)-1], node)
	default:
		return fmt.Errorf("cannot replace in %T", parent)
	}
}

// replaceParent writes a modified array back into its parent. Maps are
// modified in place, so only slices need this treatment.
func replaceParent(doc *interface{}, tokens []string, value interface{}) error {
	if len(tokens) == 0 {
		*doc = value
		return nil
	}
	parent, err := getValue(*doc, tokens[:len(tokens)-1])
	if err != nil {
		return err
	}
	last := tokens[len(tokens)-1]
	switch node := parent.(type) {
	case map[string]interface{}:
		node[last] = value
		return nil
	case []interface{}:
		idx, err := arrayIndex(last, len(node), false)
		if err != nil {
			return err
		}
		node[idx] = value
		return replaceParent(doc, tokens[:len(tokens)-1], node)
	default:
		return fmt.Errorf("cannot replace in %T", parent)
	}
}

func arrayIndex(token string, length int, allowEnd bool) (int, error) {
	if token == "-" && allowEnd {
		return length, nil
	}
	idx, err := strconv.Atoi(token)
	if err != nil || idx < 0 {
		return 0, fmt.Errorf("invalid array index %q", token)
	}
	if idx > length || (idx == length && !allowEnd) {
		return 0, fmt.Errorf("array index %d out of range", idx)
	}
	return idx, nil
}

func deepCopyValue(v interface{}) interface{} {
	switch node := v.(type) {
	case map[string]interface{}:
		cp := make(map[string]interface{}, len(node))
		for k, val := range node {
			cp[k] = deepCopyValue(val)
		}
		return cp
	case []interface{}:
		cp := make([]interface{}, len(node))
		for i, val := range node {
			cp[i] = deepCopyValue(val)
		}
		return cp
	default:
		return v
	}
}

// jsonEqual compares two decoded JSON values, treating json.Number and
// float64 representations of the same number as equal.
func jsonEqual(a, b interface{}) bool {
	return reflect.DeepEqual(normalizeJSON(a), normalizeJSON(b))
}

func normalizeJSON(v interface{}) interface{} {
	switch node := v.(type) {
	case json.Number:
		if f, err := node.Float64(); err == nil {
			return f
		}
		return node.String()
	case map[string]interface{}:
		out := make(map[string]interface{}, len(node))
		for k, val := range node {
			out[k] = normalizeJSON(val)
		}
		return out
	case []interface{}:
		out := make([]interface{}, len(node))
		for i, val := range node {
			out[i] = normalizeJSON(val)
		}
		return out
	default:
		return v
	}
}
