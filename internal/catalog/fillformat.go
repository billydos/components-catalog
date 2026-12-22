package catalog

import (
	"strings"

	"github.com/billydos/components-catalog/internal/domain"
)

// Ключи формата наполнения, зарезервированные служебными секциями
// (docs/fill-format.md). Реестр — единственный источник для читателя
// формата (internal/importer/reader.go) и инвариантов метасхемы:
// коды условий, имена секций групп и секции классов корня не могут
// совпадать с зарезервированными ключами — такие определения каталога
// невыразимы в файле наполнения, round-trip их искажает.

// KindSection — ключ секции корня формата наполнения для класса:
// код класса с «s» (transistors, diodes, resistors, capacitors,
// relays; docs/fill-format.md §2).
func KindSection(k domain.Kind) string { return string(k) + "s" }

// RootSectionReserved сообщает, зарезервирован ли ключ корня формата
// наполнения (catalog, sources; docs/fill-format.md §2): секция класса
// с таким именем неотличима от служебной — записи класса невыразимы.
func RootSectionReserved(name string) bool {
	return name == "catalog" || name == "sources"
}

// ValueKeyReserved сообщает, зарезервирован ли ключ объекта значения
// секции группы: parameter, value, min, max, text (docs/fill-format.md §4).
func ValueKeyReserved(key string) bool {
	switch key {
	case "parameter", "value", "min", "max", "text":
		return true
	}
	return false
}

// RecordKeyReserved сообщает, служебный ли ключ записи формата наполнения:
// name, system, fields, attributes, manufacturers, variants, analogs,
// synonyms, sources (docs/fill-format.md §3).
func RecordKeyReserved(key string) bool {
	switch key {
	case "name", "system", "fields", "attributes", "manufacturers",
		"variants", "analogs", "synonyms", "sources":
		return true
	}
	return false
}

// reservedSectionName сообщает, недопустимо ли имя для секции группы:
// совпадает со служебным ключом записи (RecordKeyReserved), ключом label
// исполнения (docs/fill-format.md §6), ключом корня catalog либо секцией
// класса корня (§2).
func reservedSectionName(kinds []KindDef, name string) bool {
	if RecordKeyReserved(name) || name == "label" || name == "catalog" {
		return true
	}
	for _, k := range kinds {
		if KindSection(k.Code) == name {
			return true
		}
	}
	return false
}

// EditSectionName сообщает, означает ли ключ операцию над секцией.
// В старой базе такой ключ мог совпадать с именем секции другой группы.
func (sn *Snapshot) EditSectionName(name string) bool {
	if name == "variants_update" {
		return true
	}
	for _, suffix := range []string{"_add", "_remove"} {
		if base, ok := strings.CutSuffix(name, suffix); ok {
			_, group := sn.GroupBySection(base)
			return group || RecordKeyReserved(base) && base != "system" && base != "name"
		}
	}
	return false
}

// newEditCollision запрещает вводить неоднозначные ключи. Прежняя
// коллизия не должна мешать независимым правкам каталога или исправлению
// нескольких таких имён по одному.
func (sn *Snapshot) newEditCollision(base *Snapshot, group GroupDef) bool {
	if !sn.EditSectionName(group.SectionName) {
		return false
	}
	old, ok := base.Group(group.Code)
	return !ok || old.SectionName != group.SectionName || !base.EditSectionName(group.SectionName)
}
