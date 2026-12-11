package seed

import (
	"reflect"
	"strings"
	"testing"
)

// Наборы ключей en и ru совпадают по каждой группе названий (en —
// канонический, ru — полная локаль), тексты непусты: расхождение исходных
// текстов замечается на месте, а не по косвенным признакам снимка.
func TestSeedNamesMirror(t *testing.T) {
	en, ru := reflect.ValueOf(namesEn()), reflect.ValueOf(namesRu())
	if en.Type() != ru.Type() {
		t.Fatalf("типы en (%s) и ru (%s) разошлись", en.Type(), ru.Type())
	}
	typ := en.Type()
	for i := range typ.NumField() {
		group := typ.Field(i).Name
		assertNamesMirror(t, group, en.Field(i), ru.Field(i))
	}
}

// assertNamesMirror — рекурсивная сверка карт названий (значение — текст
// либо вложенная карта enum-значений).
func assertNamesMirror(t *testing.T, group string, en, rv reflect.Value) {
	t.Helper()
	if en.Len() == 0 {
		t.Errorf("%s: пустая группа", group)
	}
	for _, key := range en.MapKeys() {
		code := key.String()
		other := rv.MapIndex(key)
		if !other.IsValid() {
			t.Errorf("%s: ключ %q есть в en, отсутствует в ru", group, code)
			continue
		}
		if en.Type().Elem().Kind() == reflect.Map {
			assertNamesMirror(t, group+"."+code, en.MapIndex(key), other)
			continue
		}
		if strings.TrimSpace(en.MapIndex(key).String()) == "" || strings.TrimSpace(other.String()) == "" {
			t.Errorf("%s: пустой текст %q", group, code)
		}
	}
	for _, key := range rv.MapKeys() {
		if !en.MapIndex(key).IsValid() {
			t.Errorf("%s: ключ %q есть в ru, отсутствует в en", group, key.String())
		}
	}
}
