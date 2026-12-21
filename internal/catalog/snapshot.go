package catalog

import (
	"cmp"
	"slices"
	"sync"

	"github.com/billydos/components-catalog/internal/domain"
)

// ValueType — тип значения параметра каталога (docs/plan/03-data-model.md §6):
// exact (точное), at_least (не менее, с необязательной верхней границей),
// at_most (не более), range (диапазон), limits (одностороннее ограничение
// любого направления либо диапазон: не менее / не более / min..max), text, enum.
type ValueType string

// Реестр типов значений параметров (DB-значения колонки value_type).
const (
	ValueExact   ValueType = "exact"
	ValueAtLeast ValueType = "at_least"
	ValueAtMost  ValueType = "at_most"
	ValueRange   ValueType = "range"
	ValueLimits  ValueType = "limits"
	ValueText    ValueType = "text"
	ValueEnum    ValueType = "enum"
)

// Valid сообщает, входит ли тип значения в реестр.
func (t ValueType) Valid() bool {
	switch t {
	case ValueExact, ValueAtLeast, ValueAtMost, ValueRange, ValueLimits, ValueText, ValueEnum:
		return true
	}
	return false
}

// Numeric сообщает, численный ли тип (для проверок единиц и enum-значений).
func (t ValueType) Numeric() bool {
	switch t {
	case ValueExact, ValueAtLeast, ValueAtMost, ValueRange, ValueLimits:
		return true
	}
	return false
}

// AttrType — тип значения атрибута (docs/plan/03-data-model.md §10):
// text | text_list | bool | int | number | enum, а также локализуемые
// тексты ltext | ltext_list (D14: значение без языка либо варианты по
// языкам — переводы хранятся строкой на язык).
type AttrType string

// Реестр типов значений атрибутов (DB-значения колонки value_type).
const (
	AttrText      AttrType = "text"
	AttrTextList  AttrType = "text_list"
	AttrLText     AttrType = "ltext"
	AttrLTextList AttrType = "ltext_list"
	AttrBool      AttrType = "bool"
	AttrInt       AttrType = "int"
	AttrNumber    AttrType = "number"
	AttrEnum      AttrType = "enum"
)

// Valid сообщает, входит ли тип атрибута в реестр.
func (t AttrType) Valid() bool {
	switch t {
	case AttrText, AttrTextList, AttrLText, AttrLTextList, AttrBool, AttrInt, AttrNumber, AttrEnum:
		return true
	}
	return false
}

// Localizable сообщает, принимает ли тип варианты по языкам (ltext,
// ltext_list): текст для чтения, который может иметь переводы.
func (t AttrType) Localizable() bool {
	return t == AttrLText || t == AttrLTextList
}

// List сообщает, является ли значение списком элементов (text_list,
// ltext_list).
func (t AttrType) List() bool {
	return t == AttrTextList || t == AttrLTextList
}

// ConditionMode — роль условия в наборе условий параметра: required
// (обязательно) либо optional (допустимо; остальные условия набора
// запрещены — docs/plan/02-database.md §2.2).
type ConditionMode string

// Реестр режимов условий набора.
const (
	ModeRequired ConditionMode = "required"
	ModeOptional ConditionMode = "optional"
)

// Valid сообщает, входит ли режим в реестр.
func (m ConditionMode) Valid() bool {
	return m == ModeRequired || m == ModeOptional
}

// Priority — градация значимости параметра каталога (docs/plan/03-data-model.md
// §5): primary (основной — параметр первой необходимости при выборе
// компонента), secondary (дополнительный — градация по умолчанию), tertiary
// (побочный — пост-тестовые и узкоспециальные характеристики). Пустая строка —
// не задано, ранжируется как secondary. Отображаемое название градации —
// данные каталога (D15).
type Priority string

// Реестр градаций значимости параметров (DB-значения колонки priority).
const (
	PriorityPrimary   Priority = "primary"
	PrioritySecondary Priority = "secondary"
	PriorityTertiary  Priority = "tertiary"
)

// Valid сообщает, входит ли градация в реестр.
func (p Priority) Valid() bool {
	return p == PriorityPrimary || p == PrioritySecondary || p == PriorityTertiary
}

// OrDefault возвращает градацию для отображения и канонического порядка:
// не задано (пустая строка) трактуется как secondary.
func (p Priority) OrDefault() Priority {
	if p == "" {
		return PrioritySecondary
	}
	return p
}

// Rank — ранг градации в каноническом порядке параметров: меньше — значимее;
// не задано (пустая строка) ранжируется как secondary.
func (p Priority) Rank() int {
	switch p {
	case PriorityPrimary:
		return 1
	case PriorityTertiary:
		return 3
	default:
		return 2
	}
}

// CompareParameterDefs — канонический порядок определений параметров
// (план 03 §5.1/§7): градация значимости (не задано ранжируется как
// secondary), внутри градации SortOrder, при равенстве — код. Единая
// реализация для слияния значений и карточки (service) и справки
// catalog list (cli) — порядок не расходится между слоями.
func CompareParameterDefs(a, b ParameterDef) int {
	if c := cmp.Compare(a.Priority.OrDefault().Rank(), b.Priority.OrDefault().Rank()); c != 0 {
		return c
	}
	if c := cmp.Compare(a.SortOrder, b.SortOrder); c != 0 {
		return c
	}
	return cmp.Compare(a.Code, b.Code)
}

// KindDef — строка таблицы kinds: класс приборов. Отображаемое название —
// данные каталога (D15).
type KindDef struct {
	Code domain.Kind
}

// SystemDef — строка таблицы designation_systems: система обозначений.
// Отображаемые имя и пояснение — данные каталога (D15).
type SystemDef struct {
	Code domain.System
}

// SystemKindRef — строка таблицы designation_system_kinds: применимость
// системы обозначений к классу (docs/plan/03-data-model.md §1.1).
type SystemKindRef struct {
	System domain.System
	Kind   domain.Kind
}

// UnitDef — строка таблицы units: каноническая единица измерения (код —
// латиница). Название и символ — данные каталога (D15).
type UnitDef struct {
	Code string
}

// CategoryDef — строка таблицы categories: код классификационного поля
// category (применение/характеристика прибора — переключательный,
// импульсный, малошумящий…; ортогонален подклассу — функции перехода).
// Словарь — данные каталога (расширяется секцией catalog без правки
// кода); отображаемое название — данные каталога (D15), код без
// названия отображается кодом.
type CategoryDef struct {
	Code string
}

// SourceTypeDef — строка таблицы source_types: код словаря типов
// источников данных записи (план 03 §13): book, handbook, journal,
// standard, spec, datasheet, web. Словарь — данные каталога (расширяется
// секцией catalog); отображаемое название — данные каталога (D15),
// код без названия отображается кодом.
type SourceTypeDef struct {
	Code string
}

// ConditionDef — строка таблицы conditions: условие измерения/контекста
// значения. Unit "" — безразмерное условие; AllowNegative разрешает
// неположительные значения (temp), по умолчанию условия положительны.
// Отображаемое название — данные каталога (D15).
type ConditionDef struct {
	Code          string
	Unit          string
	AllowNegative bool
}

// GroupDef — строка таблицы parameter_groups: группа параметров с именем
// секции файла наполнения и REST (SectionName — ключ формата, ASCII).
// Отображаемое название группы — данные каталога (D15).
type GroupDef struct {
	Code        string
	SectionName string
	SortOrder   int
}

// ConditionSetItem — элемент набора условий параметра: условие, режим
// (required/optional) и необязательная константа fixed_value (допустима
// только при mode = required: значение в файле можно опустить либо задать
// равным fixed_value — docs/plan/02-database.md §2.2).
type ConditionSetItem struct {
	Condition  string
	Mode       ConditionMode
	FixedValue *float64
}

// ConditionSet — альтернативный набор условий параметра: значение корректно,
// если его условия подходят хотя бы к одному набору.
type ConditionSet struct {
	No    int
	Items []ConditionSetItem
}

// ParameterDef — строка таблицы parameters вместе с применимостью к классам
// (parameter_kinds), enum-значениями и наборами условий. Kinds пуст —
// параметр применим ко всем классам, включая добавленные в будущем (D7).
// DisplayName параметра — данные каталога (D15).
type ParameterDef struct {
	Code           string
	Group          string
	Unit           string
	ValueType      ValueType
	Ceiling        *float64
	AllowNegative  bool
	ValidationRule string
	Priority       Priority
	SortOrder      int
	Active         bool
	Kinds          []domain.Kind
	EnumValues     []string
	ConditionSets  []ConditionSet
}

// AppliesTo сообщает, применим ли параметр к классу записи (D7).
func (p *ParameterDef) AppliesTo(kind domain.Kind) bool {
	return len(p.Kinds) == 0 || slices.Contains(p.Kinds, kind)
}

// AttributeDef — строка таблицы attributes вместе с применимостью к классам
// (attribute_kinds) и enum-значениями. Kinds пуст — все классы (D7).
// DisplayName атрибута — данные каталога (D15).
type AttributeDef struct {
	Code           string
	GroupName      string
	Type           AttrType
	Unit           string
	ValidationRule string
	SortOrder      int
	Active         bool
	Kinds          []domain.Kind
	EnumValues     []string
}

// AppliesTo сообщает, применим ли атрибут к классу записи (D7).
func (a *AttributeDef) AppliesTo(kind domain.Kind) bool {
	return len(a.Kinds) == 0 || slices.Contains(a.Kinds, kind)
}

// RuleDef — строка таблицы validation_rules: именованный код-валидатор;
// реализации — в реестре этого пакета, привязка — данными. Строка — якорь
// FK; описание правила — данные каталога (D15).
type RuleDef struct {
	Code string
}

// KindRuleRef — строка таблицы kind_validation_rules: правило, проверяемое
// для записи класса в целом (когда привязка к отдельному параметру
// бессмысленна — матрицы исполнений).
type KindRuleRef struct {
	Kind domain.Kind
	Rule string
}

// Snapshot — иммутабельный снимок каталога: все определения (классы,
// системы обозначений и применимость, семейства, единицы, условия, группы,
// параметры с применимостью/enum/наборами условий, атрибуты, именованные
// правила и их привязка к классам) и хранимые названия всех кодов каталога
// и словарей, связанных с кодом (D14, D15). Заполняется транспортом (storage,
// этап 3) либо применением каталога (ApplyCatalog); после заполнения
// не мутирует — кэш заменяет снимок целиком по указателю
// (docs/plan/01-architecture.md §2.2).
type Snapshot struct {
	Revision    int64
	Kinds       []KindDef
	Systems     []SystemDef
	SystemKinds []SystemKindRef
	Units       []UnitDef
	Categories  []CategoryDef
	SourceTypes []SourceTypeDef
	Conditions  []ConditionDef
	Groups      []GroupDef
	Parameters  []ParameterDef
	Attributes  []AttributeDef
	Rules       []RuleDef
	KindRules   []KindRuleRef

	// Names — хранимые названия определений (таблица catalog_names) в
	// каноническом порядке групп; на свежей базе — названия сида (D15),
	// на существующей — названия, перенесённые шагом миграции и
	// импортами каталога.
	Names []NameRow

	once      sync.Once
	idx       *snapshotIndex
	namesOnce sync.Once // индекс названий: строится при первом обращении
	nameIdx   map[NameKey]Localized
}

type systemKindKey struct {
	system domain.System
	kind   domain.Kind
}

type snapshotIndex struct {
	kinds         map[domain.Kind]int
	systems       map[domain.System]int
	units         map[string]int
	categories    map[string]int
	sourceTypes   map[string]int
	conditions    map[string]int
	groups        map[string]int
	groupSections map[string]int
	parameters    map[string]int
	attributes    map[string]int
	systemKinds   map[systemKindKey]bool
	kindRules     map[domain.Kind][]string
}

// index строит карты поиска один раз при первом обращении; снимок
// считается заполненным до начала чтения.
func (s *Snapshot) index() *snapshotIndex {
	s.once.Do(func() {
		idx := &snapshotIndex{
			kinds:         make(map[domain.Kind]int, len(s.Kinds)),
			systems:       make(map[domain.System]int, len(s.Systems)),
			units:         make(map[string]int, len(s.Units)),
			categories:    make(map[string]int, len(s.Categories)),
			sourceTypes:   make(map[string]int, len(s.SourceTypes)),
			conditions:    make(map[string]int, len(s.Conditions)),
			groups:        make(map[string]int, len(s.Groups)),
			groupSections: make(map[string]int, len(s.Groups)),
			parameters:    make(map[string]int, len(s.Parameters)),
			attributes:    make(map[string]int, len(s.Attributes)),
			systemKinds:   make(map[systemKindKey]bool, len(s.SystemKinds)),
			kindRules:     make(map[domain.Kind][]string),
		}
		for i := range s.Kinds {
			idx.kinds[s.Kinds[i].Code] = i
		}
		for i := range s.Systems {
			idx.systems[s.Systems[i].Code] = i
		}
		for i := range s.Units {
			idx.units[s.Units[i].Code] = i
		}
		for i := range s.Categories {
			idx.categories[s.Categories[i].Code] = i
		}
		for i := range s.SourceTypes {
			idx.sourceTypes[s.SourceTypes[i].Code] = i
		}
		for i := range s.Conditions {
			idx.conditions[s.Conditions[i].Code] = i
		}
		for i := range s.Groups {
			idx.groups[s.Groups[i].Code] = i
			if _, busy := idx.groupSections[s.Groups[i].SectionName]; !busy {
				idx.groupSections[s.Groups[i].SectionName] = i
			}
		}
		for i := range s.Parameters {
			idx.parameters[s.Parameters[i].Code] = i
		}
		for i := range s.Attributes {
			idx.attributes[s.Attributes[i].Code] = i
		}
		for i := range s.SystemKinds {
			r := &s.SystemKinds[i]
			idx.systemKinds[systemKindKey{r.System, r.Kind}] = true
		}
		for i := range s.KindRules {
			r := &s.KindRules[i]
			idx.kindRules[r.Kind] = append(idx.kindRules[r.Kind], r.Rule)
		}
		s.idx = idx
	})
	return s.idx
}

// Kind ищет класс по коду.
func (s *Snapshot) Kind(code domain.Kind) (KindDef, bool) {
	if s == nil {
		return KindDef{}, false
	}
	i, ok := s.index().kinds[code]
	if !ok {
		return KindDef{}, false
	}
	return s.Kinds[i], true
}

// System ищет систему обозначений по коду.
func (s *Snapshot) System(code domain.System) (SystemDef, bool) {
	if s == nil {
		return SystemDef{}, false
	}
	i, ok := s.index().systems[code]
	if !ok {
		return SystemDef{}, false
	}
	return s.Systems[i], true
}

// SystemAppliesTo сообщает, применима ли система обозначений к классу.
func (s *Snapshot) SystemAppliesTo(system domain.System, kind domain.Kind) bool {
	if s == nil {
		return false
	}
	return s.index().systemKinds[systemKindKey{system, kind}]
}

// Unit ищет единицу по коду.
func (s *Snapshot) Unit(code string) (UnitDef, bool) {
	if s == nil {
		return UnitDef{}, false
	}
	i, ok := s.index().units[code]
	if !ok {
		return UnitDef{}, false
	}
	return s.Units[i], true
}

// Category ищет код словаря категорий (поле category).
func (s *Snapshot) Category(code string) (CategoryDef, bool) {
	if s == nil {
		return CategoryDef{}, false
	}
	i, ok := s.index().categories[code]
	if !ok {
		return CategoryDef{}, false
	}
	return s.Categories[i], true
}

// CategoryCodes перечисляет коды словаря категорий в порядке строк снимка
// (аргумент перечня допустимых в сообщениях об ошибках).
func (s *Snapshot) CategoryCodes() []string {
	if s == nil {
		return nil
	}
	out := make([]string, 0, len(s.Categories))
	for _, c := range s.Categories {
		out = append(out, c.Code)
	}
	return out
}

// SourceType ищет код словаря типов источников (source_types).
func (s *Snapshot) SourceType(code string) (SourceTypeDef, bool) {
	if s == nil {
		return SourceTypeDef{}, false
	}
	i, ok := s.index().sourceTypes[code]
	if !ok {
		return SourceTypeDef{}, false
	}
	return s.SourceTypes[i], true
}

// SourceTypeCodes перечисляет коды словаря типов источников в порядке
// строк снимка (аргумент перечня допустимых в сообщениях об ошибках).
func (s *Snapshot) SourceTypeCodes() []string {
	if s == nil {
		return nil
	}
	out := make([]string, 0, len(s.SourceTypes))
	for _, t := range s.SourceTypes {
		out = append(out, t.Code)
	}
	return out
}

// Condition ищет условие по коду.
func (s *Snapshot) Condition(code string) (ConditionDef, bool) {
	if s == nil {
		return ConditionDef{}, false
	}
	i, ok := s.index().conditions[code]
	if !ok {
		return ConditionDef{}, false
	}
	return s.Conditions[i], true
}

// Group ищет группу параметров по коду.
func (s *Snapshot) Group(code string) (GroupDef, bool) {
	if s == nil {
		return GroupDef{}, false
	}
	i, ok := s.index().groups[code]
	if !ok {
		return GroupDef{}, false
	}
	return s.Groups[i], true
}

// GroupBySection ищет группу по имени секции файла наполнения.
func (s *Snapshot) GroupBySection(section string) (GroupDef, bool) {
	if s == nil {
		return GroupDef{}, false
	}
	i, ok := s.index().groupSections[section]
	if !ok {
		return GroupDef{}, false
	}
	return s.Groups[i], true
}

// Parameter ищет параметр по коду; указатель стабилен, пока жив снимок.
func (s *Snapshot) Parameter(code string) (*ParameterDef, bool) {
	if s == nil {
		return nil, false
	}
	i, ok := s.index().parameters[code]
	if !ok {
		return nil, false
	}
	return &s.Parameters[i], true
}

// Attribute ищет атрибут по коду; указатель стабилен, пока жив снимок.
func (s *Snapshot) Attribute(code string) (*AttributeDef, bool) {
	if s == nil {
		return nil, false
	}
	i, ok := s.index().attributes[code]
	if !ok {
		return nil, false
	}
	return &s.Attributes[i], true
}

// RulesForKind возвращает коды именованных правил, привязанных к классу
// записи (kind_validation_rules), в порядке строк снимка.
func (s *Snapshot) RulesForKind(kind domain.Kind) []string {
	if s == nil {
		return nil
	}
	return s.index().kindRules[kind]
}

// RowsEqual сообщает, совпадают ли все определения двух снимков (ревизия
// и поисковые индексы не участвуют). Сравнение — по множествам строк:
// чтение из БД упорядочивает разделы канонически (по коду), применение
// каталога сохраняет порядок действующих строк и дописывает новые в конец
// — порядок строк и подсписков (применимость к классам, enum-значения,
// элементы наборов условий) хранением не фиксируется. Опора детекции
// «применение ничего не меняет»: повторный импорт идентичного каталога
// не пишет и не двигает ревизию (как Skipped у записей).
func RowsEqual(a, b *Snapshot) bool {
	if a == nil || b == nil {
		return a == b
	}
	return setsEqual(a.Kinds, b.Kinds) &&
		setsEqual(a.Systems, b.Systems) &&
		setsEqual(a.SystemKinds, b.SystemKinds) &&
		setsEqual(a.Units, b.Units) &&
		setsEqual(a.Categories, b.Categories) &&
		setsEqual(a.SourceTypes, b.SourceTypes) &&
		setsEqual(a.Conditions, b.Conditions) &&
		setsEqual(a.Groups, b.Groups) &&
		setsEqual(a.Rules, b.Rules) &&
		setsEqual(a.KindRules, b.KindRules) &&
		rowsEqual(a.Parameters, b.Parameters,
			func(r ParameterDef) string { return r.Code }, parametersEqual) &&
		rowsEqual(a.Attributes, b.Attributes,
			func(r AttributeDef) string { return r.Code }, attributesEqual) &&
		setsEqual(a.Names, b.Names)
}

// setsEqual — равенство множеств сравнимых строк (дубликаты в снимке
// исключены валидацией метасхемы и ключами БД).
func setsEqual[T comparable](a, b []T) bool {
	if len(a) != len(b) {
		return false
	}
	seen := make(map[T]bool, len(a))
	for _, v := range a {
		seen[v] = true
	}
	for _, v := range b {
		if !seen[v] {
			return false
		}
	}
	return true
}

// rowsEqual — равенство разделов с уникальным ключом строки: равные длины
// и совпадение строк одного ключа (порядок не важен).
func rowsEqual[T any, K comparable](a, b []T, key func(T) K, eq func(T, T) bool) bool {
	if len(a) != len(b) {
		return false
	}
	byKey := make(map[K]T, len(b))
	for _, r := range b {
		byKey[key(r)] = r
	}
	for _, r := range a {
		br, ok := byKey[key(r)]
		if !ok || !eq(r, br) {
			return false
		}
	}
	return true
}

// parametersEqual — равенство строк параметров по всем полям, включая
// подсписки (применимость, enum, наборы условий).
func parametersEqual(a, b ParameterDef) bool {
	return a.Code == b.Code && a.Group == b.Group && a.Unit == b.Unit &&
		a.Priority == b.Priority && a.SortOrder == b.SortOrder && parameterRulesEqual(a, b)
}

func parameterRulesEqual(a, b ParameterDef) bool {
	return a.ValueType == b.ValueType && a.AllowNegative == b.AllowNegative &&
		a.ValidationRule == b.ValidationRule && a.Active == b.Active &&
		floatPtrEqual(a.Ceiling, b.Ceiling) &&
		setsEqual(a.Kinds, b.Kinds) &&
		setsEqual(a.EnumValues, b.EnumValues) &&
		rowsEqual(a.ConditionSets, b.ConditionSets,
			func(r ConditionSet) int { return r.No }, conditionSetsEqual)
}

// attributesEqual — равенство строк атрибутов по всем полям, включая
// подсписки (применимость, enum).
func attributesEqual(a, b AttributeDef) bool {
	return a.Code == b.Code && a.GroupName == b.GroupName && a.Unit == b.Unit &&
		a.SortOrder == b.SortOrder && attributeRulesEqual(a, b)
}

func attributeRulesEqual(a, b AttributeDef) bool {
	return a.Type == b.Type && a.ValidationRule == b.ValidationRule && a.Active == b.Active &&
		setsEqual(a.Kinds, b.Kinds) && setsEqual(a.EnumValues, b.EnumValues)
}

// conditionSetsEqual — равенство наборов условий (элементы — множеством:
// условия набора уникальны, порядок хранением не фиксируется).
func conditionSetsEqual(a, b ConditionSet) bool {
	return rowsEqual(a.Items, b.Items,
		func(r ConditionSetItem) string { return r.Condition }, conditionItemsEqual)
}

// conditionItemsEqual — равенство элементов набора условий.
func conditionItemsEqual(a, b ConditionSetItem) bool {
	return a.Mode == b.Mode && floatPtrEqual(a.FixedValue, b.FixedValue)
}

// floatPtrEqual — равенство необязательных чисел (nil — «не задано»).
func floatPtrEqual(a, b *float64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// Clone глубоко копирует снимок (основа для применения каталога).
func (s *Snapshot) Clone() *Snapshot {
	if s == nil {
		return &Snapshot{}
	}
	out := &Snapshot{
		Revision:    s.Revision,
		Kinds:       slices.Clone(s.Kinds),
		Systems:     slices.Clone(s.Systems),
		SystemKinds: slices.Clone(s.SystemKinds),
		Units:       slices.Clone(s.Units),
		Categories:  slices.Clone(s.Categories),
		SourceTypes: slices.Clone(s.SourceTypes),
		Conditions:  slices.Clone(s.Conditions),
		Groups:      slices.Clone(s.Groups),
		Parameters:  slices.Clone(s.Parameters),
		Attributes:  slices.Clone(s.Attributes),
		Rules:       slices.Clone(s.Rules),
		KindRules:   slices.Clone(s.KindRules),
		Names:       slices.Clone(s.Names),
	}
	for i := range out.Parameters {
		p := &out.Parameters[i]
		p.Kinds = slices.Clone(p.Kinds)
		p.EnumValues = slices.Clone(p.EnumValues)
		if p.Ceiling != nil {
			c := *p.Ceiling
			p.Ceiling = &c
		}
		sets := make([]ConditionSet, len(p.ConditionSets))
		for j, set := range p.ConditionSets {
			items := make([]ConditionSetItem, len(set.Items))
			for k, it := range set.Items {
				if it.FixedValue != nil {
					fv := *it.FixedValue
					items[k] = ConditionSetItem{Condition: it.Condition, Mode: it.Mode, FixedValue: &fv}
					continue
				}
				items[k] = it
			}
			sets[j] = ConditionSet{No: set.No, Items: items}
		}
		p.ConditionSets = sets
	}
	for i := range out.Attributes {
		a := &out.Attributes[i]
		a.Kinds = slices.Clone(a.Kinds)
		a.EnumValues = slices.Clone(a.EnumValues)
	}
	return out
}
