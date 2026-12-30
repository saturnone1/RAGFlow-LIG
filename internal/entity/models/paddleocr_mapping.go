package models

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

func decodePaddleTemplate(raw json.RawMessage) (any, error) {
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, nil
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		if strings.TrimSpace(text) == "" {
			return nil, nil
		}
		raw = []byte(text)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if decoder.Decode(&value) != nil || !json.Valid(raw) {
		return nil, errors.New("PaddleOCR request template must contain valid JSON")
	}
	switch value.(type) {
	case map[string]any, []any:
		return value, nil
	default:
		return nil, errors.New("PaddleOCR request template must be a JSON object or array")
	}
}

func expandPaddleTemplate(template any, values map[string]any) (any, bool, error) {
	usesFile := false
	var expand func(any) (any, error)
	expand = func(value any) (any, error) {
		switch value := value.(type) {
		case string:
			if value == "{{file_base64}}" {
				usesFile = true
			}
			if replacement, ok := values[value]; ok {
				return replacement, nil
			}
			var result strings.Builder
			for {
				prefix, tail, found := strings.Cut(value, "{{")
				if !found {
					result.WriteString(value)
					return result.String(), nil
				}
				result.WriteString(prefix)
				name, rest, closed := strings.Cut(tail, "}}")
				if !closed {
					return nil, errors.New("PaddleOCR request template has an unclosed variable")
				}
				token := "{{" + name + "}}"
				replacement, ok := values[token]
				if !ok {
					return nil, errors.New("PaddleOCR request template has an unsupported variable")
				}
				if token == "{{file_base64}}" {
					usesFile = true
				}
				result.WriteString(fmt.Sprint(replacement))
				value = rest
			}
		case map[string]any:
			result := make(map[string]any, len(value))
			for key, child := range value {
				next, err := expand(child)
				if err != nil {
					return nil, err
				}
				result[key] = next
			}
			return result, nil
		case []any:
			result := make([]any, len(value))
			for index, child := range value {
				next, err := expand(child)
				if err != nil {
					return nil, err
				}
				result[index] = next
			}
			return result, nil
		default:
			return value, nil
		}
	}
	result, err := expand(template)
	return result, usesFile, err
}

func paddlePointerTokens(pointer string) ([]string, error) {
	if pointer == "" {
		return nil, nil
	}
	if !strings.HasPrefix(pointer, "/") {
		return nil, errors.New("PaddleOCR response path must be a JSON Pointer starting with /")
	}
	tokens := strings.Split(pointer[1:], "/")
	for index, token := range tokens {
		for i := 0; i < len(token); i++ {
			if token[i] == '~' {
				if i+1 == len(token) || token[i+1] != '0' && token[i+1] != '1' {
					return nil, errors.New("PaddleOCR response path has an invalid JSON Pointer escape")
				}
				i++
			}
		}
		tokens[index] = strings.ReplaceAll(strings.ReplaceAll(token, "~1", "/"), "~0", "~")
	}
	return tokens, nil
}

func selectPaddleResponse(content []byte, tokens []string) (json.RawMessage, error) {
	current := json.RawMessage(content)
	for _, token := range tokens {
		trimmed := bytes.TrimSpace(current)
		if len(trimmed) == 0 {
			return nil, errors.New("PaddleOCR response path requires a JSON response")
		}
		switch trimmed[0] {
		case '{':
			var fields map[string]json.RawMessage
			if json.Unmarshal(current, &fields) != nil {
				return nil, errors.New("PaddleOCR response object is invalid")
			}
			var ok bool
			if current, ok = fields[token]; !ok {
				return nil, errors.New("PaddleOCR response path was not found")
			}
		case '[':
			var items []json.RawMessage
			if json.Unmarshal(current, &items) != nil {
				return nil, errors.New("PaddleOCR response array is invalid")
			}
			index, err := strconv.Atoi(token)
			if err != nil || token == "" || len(token) > 1 && token[0] == '0' || index < 0 || index >= len(items) {
				return nil, errors.New("PaddleOCR response array index is invalid")
			}
			for _, digit := range token {
				if digit < '0' || digit > '9' {
					return nil, errors.New("PaddleOCR response array index is invalid")
				}
			}
			current = items[index]
		default:
			return nil, errors.New("PaddleOCR response path passes through a non-container value")
		}
	}
	return current, nil
}

func mapPaddleResponse(content []byte, options paddleHTTPOptions) ([]byte, error) {
	selected, err := selectPaddleResponse(content, options.responsePath)
	if err != nil {
		return nil, err
	}
	if options.responseFormat == "text" {
		var text string
		trimmed := bytes.TrimSpace(selected)
		if len(trimmed) == 0 {
			return nil, errors.New("PaddleOCR text response is empty")
		}
		if trimmed[0] != '"' || json.Unmarshal(selected, &text) != nil {
			if len(options.responsePath) > 0 || trimmed[0] == '{' || trimmed[0] == '[' || !utf8.Valid(selected) {
				return nil, errors.New("PaddleOCR text response path must select text, not an object or array")
			}
			text = string(selected)
		}
		return json.Marshal(map[string]any{"result": map[string]any{"layoutParsingResults": []any{map[string]any{"markdown": map[string]any{"text": text}}}}})
	}
	var encoded string
	if json.Unmarshal(selected, &encoded) == nil {
		selected = []byte(encoded)
	}
	if options.responseFormat == "paddle_result" {
		if !json.Valid(selected) {
			return nil, errors.New("PaddleOCR result response path must select a JSON object")
		}
		var object map[string]json.RawMessage
		if json.Unmarshal(selected, &object) != nil || object == nil {
			return nil, errors.New("PaddleOCR result response path must select a JSON object")
		}
		return json.Marshal(map[string]json.RawMessage{"result": selected})
	}
	return selected, nil
}
