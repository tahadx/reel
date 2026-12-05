package platform

import (
	"encoding/json"
	"math"
	"reflect"
	"strconv"
	"strings"
	"sync"
)

var jsonFieldNamesCache sync.Map // reflect.Type -> map[string]bool

// UnknownFields returns the keys in data that v's struct type does not declare.
// It keeps a hand-edited or newer document's additions through a load and save.
func UnknownFields(data []byte, v any) map[string]any {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil
	}
	known := jsonFieldNames(v)
	extra := make(map[string]any)
	for key, value := range raw {
		if known[key] {
			continue
		}
		var decoded any
		if err := json.Unmarshal(value, &decoded); err != nil {
			continue
		}
		extra[key] = decoded
	}
	if len(extra) == 0 {
		return nil
	}
	return extra
}

func jsonFieldNames(v any) map[string]bool {
	typ := reflect.TypeOf(v)
	for typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	if cached, ok := jsonFieldNamesCache.Load(typ); ok {
		return cached.(map[string]bool)
	}
	keys := make(map[string]bool, typ.NumField())
	for index := 0; index < typ.NumField(); index++ {
		field := typ.Field(index)
		if !field.IsExported() {
			continue
		}
		tag := field.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name, _, _ := strings.Cut(tag, ",")
		if name == "" {
			name = field.Name
		}
		keys[name] = true
	}
	jsonFieldNamesCache.Store(typ, keys)
	return keys
}

// MarshalExtra serializes v and merges the project's unknown fields back in.
// Known fields always win over a stale extra value.
func MarshalExtra(v any, extra map[string]any) ([]byte, error) {
	base, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if len(extra) == 0 {
		return base, nil
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(base, &object); err != nil {
		return nil, err
	}
	for key, value := range extra {
		if _, known := object[key]; known {
			continue
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		object[key] = raw
	}
	return json.Marshal(object)
}

func NumberAt(record map[string]any, key string) (float64, bool) {
	value, ok := record[key].(float64)
	return value, ok
}

func StringAt(record map[string]any, key string) string {
	value, _ := record[key].(string)
	return value
}

func ObjectAt(record map[string]any, key string) (map[string]any, bool) {
	value, ok := record[key].(map[string]any)
	return value, ok
}

func NestedNumber(record map[string]any, object, key string) uint32 {
	nested, ok := ObjectAt(record, object)
	if !ok {
		return 0
	}
	value, ok := NumberAt(nested, key)
	if !ok || math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 {
		return 0
	}
	return uint32(math.Round(value))
}

func ParseFloat(text string) (float64, error) {
	return strconv.ParseFloat(text, 64)
}

func FormatFloat(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

// ExtraFields returns the keys in data that v does not know about, so a
// hand-edited project keeps its additions through a load and save.
func ExtraFields(data []byte, v any) (map[string]any, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	knownBytes, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var known map[string]json.RawMessage
	if err := json.Unmarshal(knownBytes, &known); err != nil {
		return nil, err
	}
	extra := make(map[string]any)
	for key, value := range raw {
		if _, ok := known[key]; ok {
			continue
		}
		var decoded any
		if err := json.Unmarshal(value, &decoded); err != nil {
			return nil, err
		}
		extra[key] = decoded
	}
	if len(extra) == 0 {
		return nil, nil
	}
	return extra, nil
}

// JSONFloat keeps an integral float as 2.0 rather than 2. The panel parses
// either, but a stable wire text keeps golden comparisons honest.
type JSONFloat float64

func (f JSONFloat) MarshalJSON() ([]byte, error) {
	value := float64(f)
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return []byte("null"), nil
	}
	text := strconv.FormatFloat(value, 'f', -1, 64)
	if !strings.ContainsAny(text, ".eE") {
		text += ".0"
	}
	return []byte(text), nil
}
