package httpapi

import (
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
	"github.com/billydos/components-catalog/internal/service"
)

// Разбор параметров поиска GET /api/v1/components
// (docs/plan/04-module-functionality.md §2): kind, system, q, набор id,
// словарные фильтры мультивыбора и колонки значений (повторяемые
// параметры — намеренные исключения строгости: значения набора),
// поля обозначения (коды полей разбора — реестр домена), attr.<код>,
// par.<код>(.min/.max/.exact), sort, limit, offset. Неизвестный ключ —
// ошибка (опечатки не молчат).

// queryLimit — разбор limit с потолком (поиск 200, suggest 50).
func queryLimit(values []string, max int) (int, bool, error) {
	if len(values) == 0 {
		return 0, false, nil
	}
	n, err := strconv.Atoi(values[0])
	if err != nil || n < 1 || n > max {
		return 0, true, domain.NewErrorf(domain.CodeValidationFailed, domain.MsgApiLimitRange, max)
	}
	return n, true, nil
}

// rejectDuplicateParams — строгость разбора запроса: повтор параметра —
// ошибка, молчаливый выбор первого значения маскирует опечатку
// (?q=a&q=b). Повторяемые параметры контракта (набор id поиска,
// словарные фильтры мультивыбора) исключает вызывающий — передавая имена
// без них. Без имён — все параметры в отсортированном порядке (поиск
// разбирает каждый), иначе только названные (хендлеры с фиксированным
// набором параметров посторонние ключи отвергают сами).
func rejectDuplicateParams(values url.Values, names ...string) error {
	if len(names) == 0 {
		names = slices.Sorted(maps.Keys(values))
	}
	for _, name := range names {
		if len(values[name]) > 1 {
			return domain.NewErrorf(domain.CodeValidationFailed,
				domain.MsgApiParamDuplicate, name)
		}
	}
	return nil
}

// dictionaryQueryParam — словарные поля мультивыбора: конечные
// стабильные множества значений (материал/подкласс/подстройка — реестры
// internal/domain; категория — словарь каталога), повтор параметра —
// семантика ИЛИ внутри поля. Повтор составных текстовых полей (letters,
// family, series…) — отдельное решение, остаётся 400.
func dictionaryQueryParam(name string) bool {
	switch name {
	case "material", "subclass", "adjustment", "category":
		return true
	}
	return false
}

// repeatableQueryParam — намеренно повторяемые параметры поиска: набор
// id, словарные фильтры мультивыбора и колонки значений;
// из проверки повторов их исключает parseSearchQuery.
func repeatableQueryParam(name string) bool {
	return name == "id" || name == "values" || dictionaryQueryParam(name)
}

// parseSearchQuery разбирает параметры поиска в запрос сервисного слоя;
// названия словарных фильтров канонизируются по названиям снимка каталога
// (запрошенный язык не важен — название любого хранимого языка);
// применимость фильтров к классу и типы значений проверяет сервис
// (единственная точка валидации — тексты ошибок не дублируются).
func parseSearchQuery(values url.Values, snap *catalog.Snapshot) (service.SearchQuery, error) {
	// Повторяемые параметры (набор id, словарные фильтры мультивыбора)
	// исключены из проверки повторов; потолок набора id, положительность
	// и дубликаты значений проверяет сервис, дубликаты канонических
	// кодов словарных наборов — тоже. Пустой список прочих имён — запрос
	// из одних повторяемых параметров — проверки не вызывает (пустые
	// имена в rejectDuplicateParams значат «все параметры»).
	checked := slices.DeleteFunc(slices.Sorted(maps.Keys(values)),
		func(name string) bool { return repeatableQueryParam(name) })
	if len(checked) > 0 {
		if err := rejectDuplicateParams(values, checked...); err != nil {
			return service.SearchQuery{}, err
		}
	}
	q := service.SearchQuery{
		Kind:   domain.Kind(values.Get("kind")),
		System: domain.System(values.Get("system")),
		Query:  values.Get("q"),
	}
	if vs := values["id"]; len(vs) > 0 {
		ids := make([]int64, 0, len(vs))
		for _, v := range vs {
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil {
				return q, domain.NewErrorf(domain.CodeValidationFailed, domain.MsgApiIdParam, v)
			}
			ids = append(ids, n)
		}
		q.IDs = ids
	}
	if vs := values["values"]; len(vs) > 0 {
		cols := make([]service.ValueColumn, 0, len(vs))
		for _, v := range vs {
			col, ok := parseValueColumn(v)
			if !ok {
				return q, domain.NewErrorf(domain.CodeValidationFailed, domain.MsgApiValuesCode, v)
			}
			cols = append(cols, col)
		}
		q.Values = cols
	}
	if v, exists, err := queryLimit(values["limit"], service.SearchLimitMax); err != nil {
		return q, err
	} else if exists {
		q.Limit = v
	}
	if vs := values["offset"]; len(vs) > 0 {
		n, err := strconv.Atoi(vs[0])
		if err != nil || n < 0 {
			return q, domain.NewErrorf(domain.CodeValidationFailed, domain.MsgApiOffsetNonNeg)
		}
		q.Offset = n
	}
	if vs := values["sort"]; len(vs) > 0 && strings.TrimSpace(vs[0]) != "" {
		sorts, err := parseSort(vs[0], snap)
		if err != nil {
			return q, err
		}
		q.Sort = sorts
	}

	// Остальные ключи — фильтры; обход по отсортированным именам —
	// детерминированные сообщения об ошибках.
	names := slices.Sorted(maps.Keys(values))
	for _, name := range names {
		v := values[name][0]
		numeric, known := domain.NumericDesignationField(name)
		switch {
		case reservedQueryParam(name):
			// разобраны выше
		case known && !numeric && dictionaryQueryParam(name):
			// Словарное поле мультивыбора: каждое значение
			// канонизируется (код либо название локали → код), набор —
			// семантика ИЛИ; неканонизируемое значение — ошибка по
			// первому в порядке передачи (дубликаты канонических кодов
			// отвергает сервис).
			codes := make([]string, 0, len(values[name]))
			for _, val := range values[name] {
				code, args, msgID, ok := canonicalizeFieldCode(name, val, snap)
				if !ok {
					return q, domain.NewErrorf(domain.CodeValidationFailed, msgID, args...)
				}
				codes = append(codes, code)
			}
			q.Fields = append(q.Fields, service.FieldFilter{Field: name, Texts: codes})
		case known && !numeric:
			if code, args, msgID, ok := canonicalizeFieldCode(name, v, snap); !ok {
				return q, domain.NewErrorf(domain.CodeValidationFailed, msgID, args...)
			} else {
				q.Fields = append(q.Fields, service.FieldFilter{Field: name, Text: code})
			}
		case known:
			f, err := strconv.ParseFloat(v, 64)
			if err != nil {
				return q, domain.NewErrorf(domain.CodeValidationFailed, domain.MsgApiNumberParam, name)
			}
			q.Fields = append(q.Fields, service.FieldFilter{
				Field: name, Num: f, HasNum: true, Op: service.OpEq,
			})
		case strings.HasPrefix(name, "attr."):
			f, err := parseAttrFilter(strings.TrimPrefix(name, "attr."), v)
			if err != nil {
				return q, err
			}
			q.Attributes = append(q.Attributes, f)
		case strings.HasPrefix(name, "par."):
			f, err := parseParamFilter(strings.TrimPrefix(name, "par."), v)
			if err != nil {
				return q, err
			}
			q.Parameters = append(q.Parameters, f)
		default:
			return q, domain.NewErrorf(domain.CodeValidationFailed,
				domain.MsgApiQueryParamUnknown, name)
		}
	}
	return q, nil
}

// reservedQueryParam — служебные параметры поиска (id и values разобраны
// повторяемыми наборами выше).
func reservedQueryParam(name string) bool {
	switch name {
	case "kind", "system", "q", "id", "values", "sort", "limit", "offset":
		return true
	}
	return false
}

// parseValueColumn — элемент повторяемого параметра values: код
// параметра каталога либо attr.<код атрибута>; пустой код — ошибка
// разбора (известность, применимость к классу и логические атрибуты
// проверяет сервис по снимку — единая точка валидации).
func parseValueColumn(v string) (service.ValueColumn, bool) {
	if code, ok := strings.CutPrefix(v, "attr."); ok {
		if code == "" {
			return service.ValueColumn{}, false
		}
		return service.ValueColumn{Code: code, Attr: true}, true
	}
	if v == "" {
		return service.ValueColumn{}, false
	}
	return service.ValueColumn{Code: v}, true
}

// canonicalizeFieldCode канонизирует значение словарного поля разбора
// (material, subclass, adjustment, category): код либо отображаемое
// название любого из хранимых языков → стабильный код (названия — данные
// каталога, D15). Поле base (тип записи) канонизируется как обозначение
// (верхний регистр, нормализация дефисов и пробелов). При неудаче
// возвращает аргументы и MsgID ошибки для ответа.
func canonicalizeFieldCode(field, value string, snap *catalog.Snapshot) (string, []any, domain.MsgID, bool) {
	switch field {
	case "material":
		if code, ok := snap.CodeByName(catalog.NameMaterials, value, catalog.DictionaryCodes(catalog.NameMaterials)); ok {
			return code, nil, "", true
		}
		return value, []any{value}, domain.MsgUnknownMaterial, false
	case "subclass":
		codes := catalog.DictionaryCodes(catalog.NameSubclasses)
		if code, ok := snap.CodeByName(catalog.NameSubclasses, value, codes); ok {
			return code, nil, "", true
		}
		return value, []any{value, strings.Join(codes, ", ")},
			domain.MsgUnknownSubclass, false
	case "adjustment":
		codes := catalog.DictionaryCodes(catalog.NameAdjustments)
		if code, ok := snap.CodeByName(catalog.NameAdjustments, value, codes); ok {
			return code, nil, "", true
		}
		return value, []any{value, strings.Join(codes, ", ")},
			domain.MsgUnknownAdjust, false
	case "category":
		codes := snap.CategoryCodes()
		if code, ok := snap.CodeByName(catalog.NameCategories, value, codes); ok {
			return code, nil, "", true
		}
		return value, []any{value, strings.Join(codes, ", ")},
			domain.MsgUnknownCategory, false
	case domain.FieldBase:
		canonical, err := domain.Canonicalize(value)
		if err != nil {
			if de, ok := domain.AsError(err); ok {
				return value, de.Args, de.MsgID, false
			}
			return value, []any{value}, domain.MsgSvcSearchFieldUnknown, false
		}
		return canonical, nil, "", true
	}
	// Поле не словарное — значение без канонизации.
	return value, nil, "", true
}

// parseSort — сортировка: ключи через запятую, «-» — убывание;
// «designation»/«id», код поля разбора либо код параметра каталога
// (известность по снимку, численность типа и применимость к классу
// проверяет сервис). При пересечении словарей поле разбора приоритетнее.
func parseSort(spec string, snap *catalog.Snapshot) ([]service.SortField, error) {
	parts := strings.Split(spec, ",")
	out := make([]service.SortField, 0, len(parts))
	for _, part := range parts {
		key := strings.TrimSpace(part)
		desc := false
		if strings.HasPrefix(key, "-") {
			desc, key = true, key[1:]
		}
		_, param := snap.Parameter(key)
		switch {
		case key == "designation":
			out = append(out, service.SortField{Key: key, Desc: desc})
		case key == "id":
			out = append(out, service.SortField{Key: key, Numeric: true, Desc: desc})
		case domain.KnownDesignationField(key):
			numeric, _ := domain.NumericDesignationField(key)
			out = append(out, service.SortField{Key: key, Numeric: numeric, Desc: desc})
		case param:
			out = append(out, service.SortField{Key: key, Param: true, Desc: desc})
		default:
			return nil, domain.NewErrorf(domain.CodeValidationFailed, domain.MsgApiSortKey, key)
		}
	}
	return out, nil
}

// parseAttrFilter — фильтр атрибута: значение разбирается по форме
// (число либо текст). Согласованность типа с каталогом (включая
// логические атрибуты — фильтры по ним не поддерживаются) и
// применимость к классу проверяет сервис.
func parseAttrFilter(code, value string) (service.AttributeFilter, error) {
	f := service.AttributeFilter{Attribute: code}
	if n, err := strconv.ParseFloat(value, 64); err == nil {
		f.Num, f.HasNum = n, true
		return f, nil
	}
	f.Text = value
	return f, nil
}

// parseParamFilter — параметрический фильтр: «<код>.min|.max|.exact» —
// границы, «<код>.text» либо «<код>» — текст/enum.
func parseParamFilter(name, value string) (service.ParameterFilter, error) {
	f := service.ParameterFilter{Parameter: name}
	if code, op, split := strings.Cut(name, "."); split {
		switch op {
		case "min", "max", "exact":
			n, err := strconv.ParseFloat(value, 64)
			if err != nil {
				return f, domain.NewErrorf(domain.CodeValidationFailed,
					domain.MsgApiNumberParam, "par."+name)
			}
			f.Parameter = code
			switch op {
			case "min":
				f.Min = &n
			case "max":
				f.Max = &n
			default:
				f.Exact = &n
			}
			return f, nil
		case "text":
			f.Parameter = code
			f.Text = value
			return f, nil
		default:
			// Не операция фильтра — код параметра с точкой (невалиден).
			return f, domain.NewErrorf(domain.CodeValidationFailed,
				domain.MsgApiQueryParamUnknown, "par."+name)
		}
	}
	f.Text = value
	return f, nil
}
