package components

import (
	"github.com/billydos/components-catalog/internal/catalog"
)

// Снимок каталога (App.Snapshot / CatalogService.Snapshot) и вход
// расширения каталога (CatalogService.Import; штатный путь расширения —
// файлы наполнения через Importer.ImportCatalogFile).

type (
	Snapshot       = catalog.Snapshot
	CatalogInput   = catalog.Input
	DefinitionEdit = catalog.DefinitionEdit
	NameEdit       = catalog.NameEdit
)

// Значения записей: атрибуты и параметры с условиями измерения
// (DeviceInput.Attributes, SectionInput.Values; канонические единицы).

type (
	AttributeValue = catalog.AttributeValue
	ParameterValue = catalog.ParameterValue
	ConditionValue = catalog.ConditionValue
)

// Определения каталога (поля Snapshot и CatalogInput).

type (
	KindDef          = catalog.KindDef
	SystemDef        = catalog.SystemDef
	SystemKindRef    = catalog.SystemKindRef
	UnitDef          = catalog.UnitDef
	CategoryDef      = catalog.CategoryDef
	ConditionDef     = catalog.ConditionDef
	GroupDef         = catalog.GroupDef
	ConditionSet     = catalog.ConditionSet
	ConditionSetItem = catalog.ConditionSetItem
	ParameterDef     = catalog.ParameterDef
	AttributeDef     = catalog.AttributeDef
	RuleDef          = catalog.RuleDef
	KindRuleRef      = catalog.KindRuleRef
)

// Типы значений параметров (колонка value_type параметров каталога).

type ValueType = catalog.ValueType

const (
	ValueExact   = catalog.ValueExact
	ValueAtLeast = catalog.ValueAtLeast
	ValueAtMost  = catalog.ValueAtMost
	ValueRange   = catalog.ValueRange
	ValueLimits  = catalog.ValueLimits
	ValueText    = catalog.ValueText
	ValueEnum    = catalog.ValueEnum
)

// Типы значений атрибутов (docs/plan/03-data-model.md §10). ltext и
// ltext_list — локализуемые тексты (D14): значение без объявленного языка
// (Text/Texts) либо варианты по языкам (Localized; коды языков — реестр
// domain.Language).

type AttrType = catalog.AttrType

const (
	AttrText      = catalog.AttrText
	AttrTextList  = catalog.AttrTextList
	AttrLText     = catalog.AttrLText
	AttrLTextList = catalog.AttrLTextList
	AttrBool      = catalog.AttrBool
	AttrInt       = catalog.AttrInt
	AttrNumber    = catalog.AttrNumber
	AttrEnum      = catalog.AttrEnum
)

// Локализуемые значения атрибутов и хранимые названия каталога (D14):
// Names входа каталога — карта «группа названий → тексты по языкам».

type (
	LocalizedText = catalog.LocalizedText
	Localized     = catalog.Localized
	NameEntity    = catalog.NameEntity
	NameKey       = catalog.NameKey
	NameRow       = catalog.NameRow
)

// Подразделы каталога с хранимыми названиями (ключи секции catalog файла
// наполнения).

const (
	NameKinds       = catalog.NameKinds
	NameSystems     = catalog.NameSystems
	NameUnits       = catalog.NameUnits
	NameCategories  = catalog.NameCategories
	NameSourceTypes = catalog.NameSourceTypes
	NameConditions  = catalog.NameConditions
	NameGroups      = catalog.NameGroups
	NameParameters  = catalog.NameParameters
	NameAttributes  = catalog.NameAttributes
	NameRules       = catalog.NameRules
)

// Поля хранимого названия: name — у любого именуемого подраздела, symbol —
// только units, description — только designation_systems.

const (
	NameField        = catalog.NameField
	SymbolField      = catalog.SymbolField
	DescriptionField = catalog.DescriptionField
)

// Подразделы названий словарей, связанных с кодом (D15): названия несёт
// только сид, коды — реестры internal/domain и catalog.Priority.

const (
	NameMaterials         = catalog.NameMaterials
	NameSubclasses        = catalog.NameSubclasses
	NameAdjustments       = catalog.NameAdjustments
	NameDesignationFields = catalog.NameDesignationFields
	NamePriorities        = catalog.NamePriorities
)

// Роли условий в наборе условий параметра.

type ConditionMode = catalog.ConditionMode

const (
	ModeRequired = catalog.ModeRequired
	ModeOptional = catalog.ModeOptional
)

// Градации значимости параметров (колонка priority параметров каталога,
// docs/plan/03-data-model.md §5): порядок параметров внутри секции —
// (градация, sort_order); пустая градация — не задана, ранжируется
// как secondary.

type Priority = catalog.Priority

const (
	PriorityPrimary   = catalog.PriorityPrimary
	PrioritySecondary = catalog.PrioritySecondary
	PriorityTertiary  = catalog.PriorityTertiary
)
