package domain

import "strings"

// InvalidEdit сообщает о несовместимых операциях или неверном ключе.
func InvalidEdit(field string) *Error {
	return NewErrorf(CodeValidationFailed, MsgEditInvalid, field)
}

// EditList сохраняет порядок прежних элементов и дописывает новые.
// Для значений параметров удаление по ключу и добавление с тем же
// ключом задают замену на месте. Для остальных списков пересечение запрещено.
func EditList[T any](field string, cur, add []T, remove []string, key func(T) string, equal func(T, T) bool, replace bool) ([]T, error) {
	drop := make(map[string]bool, len(remove))
	for _, k := range remove {
		if strings.TrimSpace(k) == "" || drop[k] {
			return nil, InvalidEdit(field)
		}
		drop[k] = true
	}
	pending := make(map[string]T, len(add))
	for _, v := range add {
		k := key(v)
		if _, dup := pending[k]; dup || strings.TrimSpace(k) == "" || (drop[k] && !replace) {
			return nil, InvalidEdit(field)
		}
		pending[k] = v
	}
	out := make([]T, 0, len(cur)+len(add))
	for _, v := range cur {
		k := key(v)
		if a, ok := pending[k]; ok {
			if !drop[k] && !equal(v, a) {
				return nil, NewErrorf(CodeAddConflict, MsgEditConflict, field, k)
			}
			if drop[k] {
				v = a
			}
			delete(pending, k)
		} else if drop[k] {
			continue
		}
		out = append(out, v)
	}
	for _, v := range add {
		if _, ok := pending[key(v)]; ok {
			out = append(out, v)
		}
	}
	return out, nil
}

// EditStrings применяет операции к списку строк без повторов.
func EditStrings[T ~string](field string, cur, add, remove []T) ([]T, error) {
	keys := make([]string, len(remove))
	for i, k := range remove {
		keys[i] = string(k)
	}
	return EditList(field, cur, add, keys, func(v T) string { return string(v) }, func(a, b T) bool { return a == b }, false)
}
