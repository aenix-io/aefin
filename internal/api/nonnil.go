package api

import (
	"encoding"
	"encoding/json"
	"reflect"
	"sync"
)

// nonNil returns a copy of v in which every nil slice is an empty one and
// every nil map an empty one, so that lists reach clients as [] and
// objects as {}, never as null. Records are copied, never changed in
// place: answers share them with the store. Types that marshal
// themselves, []byte and nil pointers and interfaces are left as they are.
func nonNil(v any) any {
	if v == nil {
		return nil
	}
	rv := reflect.ValueOf(v)
	if !needsFix(rv.Type()) {
		return v
	}
	return fixValue(rv).Interface()
}

var (
	marshalerType     = reflect.TypeFor[json.Marshaler]()
	textMarshalerType = reflect.TypeFor[encoding.TextMarshaler]()
	needsCache        sync.Map // reflect.Type → bool
)

func selfMarshals(t reflect.Type) bool {
	return t.Implements(marshalerType) || t.Implements(textMarshalerType) ||
		reflect.PointerTo(t).Implements(marshalerType) || reflect.PointerTo(t).Implements(textMarshalerType)
}

// needsFix reports whether a value of t can hold a nil slice or map that
// encoding/json would write as null.
func needsFix(t reflect.Type) bool {
	if v, ok := needsCache.Load(t); ok {
		return v.(bool)
	}
	needsCache.Store(t, true) // a recursive type: assume yes while looking
	r := computeNeeds(t)
	needsCache.Store(t, r)
	return r
}

func computeNeeds(t reflect.Type) bool {
	if selfMarshals(t) {
		return false
	}
	switch t.Kind() {
	case reflect.Slice:
		return t.Elem().Kind() != reflect.Uint8
	case reflect.Map, reflect.Interface:
		return true
	case reflect.Pointer, reflect.Array:
		return needsFix(t.Elem())
	case reflect.Struct:
		for i := range t.NumField() {
			f := t.Field(i)
			if f.IsExported() && f.Tag.Get("json") != "-" && needsFix(f.Type) {
				return true
			}
		}
	}
	return false
}

func fixValue(v reflect.Value) reflect.Value {
	t := v.Type()
	if !needsFix(t) {
		return v
	}
	switch t.Kind() {
	case reflect.Slice:
		n := v.Len()
		out := reflect.MakeSlice(t, n, n)
		for i := range n {
			out.Index(i).Set(fixValue(v.Index(i)))
		}
		return out
	case reflect.Map:
		out := reflect.MakeMapWithSize(t, v.Len())
		iter := v.MapRange()
		for iter.Next() {
			out.SetMapIndex(iter.Key(), fixValue(iter.Value()))
		}
		return out
	case reflect.Interface:
		if v.IsNil() {
			return v
		}
		out := reflect.New(t).Elem()
		out.Set(fixValue(v.Elem()))
		return out
	case reflect.Pointer:
		if v.IsNil() {
			return v
		}
		out := reflect.New(t.Elem())
		out.Elem().Set(fixValue(v.Elem()))
		return out
	case reflect.Array:
		out := reflect.New(t).Elem()
		for i := range v.Len() {
			out.Index(i).Set(fixValue(v.Index(i)))
		}
		return out
	case reflect.Struct:
		out := reflect.New(t).Elem()
		out.Set(v)
		for i := range t.NumField() {
			f := t.Field(i)
			if f.IsExported() && f.Tag.Get("json") != "-" && needsFix(f.Type) {
				out.Field(i).Set(fixValue(v.Field(i)))
			}
		}
		return out
	}
	return v
}
