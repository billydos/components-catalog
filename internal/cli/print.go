package cli

// Вывод карточки и разбора обозначения — слой вывода. Отображаемые
// названия классов/систем/групп/параметров/атрибутов и символы единиц —
// бандлы internal/i18n по локали команды (--lang, D9) с накладываемым
// слоем хранимых названий каталога (names, D14); значения форматируются
// с инженерными приставками (i18n.FormatValue, этап 8.4).

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
	"github.com/billydos/components-catalog/internal/i18n"
	"github.com/billydos/components-catalog/internal/service"
)

// fieldDisplayName — отображаемое имя поля разбора по локали.
func fieldDisplayName(lang i18n.Language, name string) string {
	return i18n.DesignationField(lang, name)
}

// printParsed выводит результат разбора обозначения; названия класса,
// системы и значений словарных полей — через разрешитель (с базой —
// включая хранимые названия, без базы — только бандлы).
func printParsed(w io.Writer, nm names, p domain.ParsedDesignation) {
	kindName, systemName := string(p.Kind), string(p.System)
	if k := p.Kind; k.IsValid() {
		kindName = nm.KindName(string(k))
	}
	if s := p.System; s.IsValid() {
		systemName = nm.SystemName(string(s))
	}
	fmt.Fprintln(w, nm.msg(domain.MsgCliParseHead,
		p.Designation, kindName, string(p.Kind), systemName, string(p.System)))
	for _, f := range p.Fields {
		fmt.Fprintln(w, nm.msg(domain.MsgCliFieldLine, fieldDisplayName(nm.lang, f.Name), fieldDisplayValue(nm, f)))
	}
}

// fieldDisplayValue — значение поля разбора: assembly — качественное
// (сборка/прибор), прочие числа — компактной записью локали.
func fieldDisplayValue(nm names, f domain.Field) string {
	switch f.Name {
	case "assembly":
		if f.IsNum && f.Num != 0 {
			return nm.msg(domain.MsgCliAssemblyValue)
		}
		return nm.msg(domain.MsgCliDeviceValue)
	case "material":
		// Значение словаря материалов — стабильный код (D9); отображается
		// названием локали, расширения без записи в бандле — кодом.
		return nm.MaterialName(f.Text)
	case "subclass":
		return nm.SubclassName(f.Text)
	case "adjustment":
		return nm.AdjustmentName(f.Text)
	case "category":
		return nm.CategoryName(f.Text)
	}
	if f.IsNum {
		return i18n.FormatNumber(nm.lang, f.Num)
	}
	return f.Text
}

// printCard выводит карточку записи сгруппированными секциями: заголовочный
// блок (обозначение, система, поля обозначения — значения с отступом), далее
// самостоятельные секции (атрибуты, группы параметров, исполнения,
// производители, аналоги, встречные ссылки), разделённые пустой строкой.
// Локализуемые значения атрибутов выводятся вариантом по локали команды
// (D14: откат на en и первый доступный; непереведённый текст выводится
// на своём языке).
func printCard(w io.Writer, lang i18n.Language, c *service.Card, snap *catalog.Snapshot) {
	nm := newNames(snap, lang)
	fmt.Fprintf(w, "%s — %s; id %d\n", c.Designation, nm.KindName(string(c.Kind)), c.ID)
	fmt.Fprintln(w, nm.msg(domain.MsgCliSystemLine, nm.SystemName(string(c.System)), string(c.System)))
	for _, f := range c.Fields {
		fmt.Fprintln(w, nm.msg(domain.MsgCliFieldLine, fieldDisplayName(lang, f.Name), fieldDisplayValue(nm, f)))
	}

	// Заголовочный блок — первая секция: разделитель нужен уже перед
	// следующей за ним.
	sep := true
	// section — пустая строка между секциями карточки.
	section := func() {
		if sep {
			fmt.Fprintln(w)
		}
		sep = true
	}
	if len(c.Synonyms) > 0 {
		section()
		parts := make([]string, 0, len(c.Synonyms))
		for _, s := range c.Synonyms {
			parts = append(parts, synonymDisplay(lang, s))
		}
		fmt.Fprintln(w, nm.msg(domain.MsgCliSynonyms, joinParts(parts)))
	}
	if len(c.Sources) > 0 {
		section()
		parts := make([]string, 0, len(c.Sources))
		for _, src := range c.Sources {
			parts = append(parts, sourceDisplay(nm, src))
		}
		fmt.Fprintln(w, nm.msg(domain.MsgCliSources, joinParts(parts)))
	}
	if len(c.Attributes) > 0 {
		section()
		fmt.Fprintln(w, nm.msg(domain.MsgCliHAttrs))
		printAttrLines(w, nm, c.Attributes, "")
	}
	for _, g := range c.Groups {
		section()
		fmt.Fprintf(w, "%s:\n", nm.GroupName(g.Code))
		printParamLines(w, nm, g.Values, snap, "  ")
	}
	for _, v := range c.Variants {
		section()
		label := cmp.Or(v.Label, nm.msg(domain.MsgCliNoLabel))
		fmt.Fprintln(w, nm.msg(domain.MsgCliVariantHead, label))
		if len(v.Attributes) > 0 {
			fmt.Fprintln(w, "  "+nm.msg(domain.MsgCliHAttrs))
			printAttrLines(w, nm, v.Attributes, "  ")
		}
		for _, g := range v.Groups {
			fmt.Fprintf(w, "  %s:\n", nm.GroupName(g.Code))
			printParamLines(w, nm, g.Values, snap, "    ")
		}
	}
	if tg := c.TypeGroup; tg != nil {
		section()
		siblings := make([]string, 0, len(tg.Siblings)+1)
		siblings = append(siblings, c.Designation)
		for _, s := range tg.Siblings {
			siblings = append(siblings, s.Designation)
		}
		slices.Sort(siblings)
		fmt.Fprintln(w, nm.msg(domain.MsgCliTypeGroupHead, tg.Base, strings.Join(siblings, ", ")))
		for _, d := range tg.Diffs {
			cells := make([]string, 0, len(d.Values))
			for _, v := range d.Values {
				cells = append(cells, v.Designation+" — "+valueString(nm, v.Value, snap))
			}
			fmt.Fprintln(w, nm.msg(domain.MsgCliFieldLine, nm.ParameterName(d.Parameter), strings.Join(cells, "; ")))
		}
	}
	if len(c.Manufacturers) > 0 {
		section()
		fmt.Fprintln(w, nm.msg(domain.MsgCliManufacturers, joinParts(c.Manufacturers)))
	}
	if len(c.Analogs) > 0 {
		section()
		fmt.Fprintln(w, nm.msg(domain.MsgCliAnalogs, joinParts(linkParts(c.Analogs))))
	}
	if len(c.Backlinks) > 0 {
		section()
		fmt.Fprintln(w, nm.msg(domain.MsgCliBacklinks, joinParts(linkParts(c.Backlinks))))
	}
}

// linkParts — обозначения ссылок карточки одной строкой: заметка ссылки —
// в скобках.
func linkParts(links []service.CardLink) []string {
	parts := make([]string, 0, len(links))
	for _, l := range links {
		if l.Note != "" {
			parts = append(parts, l.Designation+" ("+l.Note+")")
			continue
		}
		parts = append(parts, l.Designation)
	}
	return parts
}

// printParamLines выводит значения параметров группы карточки с базовым
// отступом indent. Значения уже в каноническом порядке каталога
// (cardGroups): градации значимости идут компактными блоками. Группа,
// охватывающая несколько градаций, делится подзаголовками градаций,
// значения блока — вложенным отступом; группа одной градации выводится
// без подзаголовка (компактность простых карточек).
func printParamLines(w io.Writer, nm names, values []service.CardValue, snap *catalog.Snapshot, indent string) {
	tiers := make([]catalog.Priority, len(values))
	for i, v := range values {
		tiers[i] = paramPriorityOf(snap, v.Parameter)
	}
	multiTier := false
	for i := 1; i < len(tiers); i++ {
		if tiers[i] != tiers[i-1] {
			multiTier = true
			break
		}
	}
	nested := indent + "  "
	for i, v := range values {
		if multiTier && (i == 0 || tiers[i] != tiers[i-1]) {
			fmt.Fprintf(w, "%s%s\n", indent, nm.msg(priorityHeadMsg(tiers[i])))
		}
		pad := indent
		if multiTier {
			pad = nested
		}
		fmt.Fprintf(w, "%s%s%s\n", pad, nm.ParameterName(v.Parameter), valueWithConditions(nm, v, snap))
	}
}

// paramPriorityOf — действующая градация значимости параметра по снимку
// каталога (неизвестный каталогу параметр в карточку не попадает —
// groupCardValues его пропускает; отсутствие градации — secondary).
func paramPriorityOf(snap *catalog.Snapshot, code string) catalog.Priority {
	if def, ok := snap.Parameter(code); ok {
		return def.Priority.OrDefault()
	}
	return catalog.PrioritySecondary
}

// priorityHeadMsg — сообщение-подзаголовок градации значимости.
func priorityHeadMsg(p catalog.Priority) domain.MsgID {
	switch p {
	case catalog.PriorityPrimary:
		return domain.MsgCliPrioPrimary
	case catalog.PriorityTertiary:
		return domain.MsgCliPrioTertiary
	default:
		return domain.MsgCliPrioSecondary
	}
}

// printAttrLines выводит значения атрибутов (записи либо исполнения)
// строками с заданным отступом: текст/enum — текст (enum-значение с
// названием — «код (название)»), text_list — заметки одной строкой через
// «; » (карточка — чтение, элемент за элементом — файл наполнения),
// числа — компактной записью локали. Код атрибута не повторяется:
// назначение — ключ файла наполнения, выводится catalog list.
func printAttrLines(w io.Writer, nm names, attrs []service.CardAttribute, indent string) {
	for _, a := range attrs {
		value := nm.attrText(a)
		if name := nm.enumValueName(a); name != "" {
			value = fmt.Sprintf("%s (%s)", value, name)
		}
		fmt.Fprintf(w, "%s%s\n", indent, nm.msg(domain.MsgCliFieldLine, nm.AttributeName(a.Code), value))
	}
}

func joinParts(parts []string) string {
	return strings.Join(parts, "; ")
}

// synonymDisplay — историческое название карточки с происхождением
// и годами употребления имени: «ПЭВ (до 1968; обозначение до 1968 года)».
func synonymDisplay(lang i18n.Language, s service.CardSynonym) string {
	var extras []string
	switch {
	case s.YearFrom != nil && s.YearTo != nil:
		extras = append(extras, fmt.Sprintf("%d–%d", *s.YearFrom, *s.YearTo))
	case s.YearFrom != nil:
		extras = append(extras, i18n.Message(lang, string(domain.MsgCliYearSince), *s.YearFrom))
	case s.YearTo != nil:
		extras = append(extras, i18n.Message(lang, string(domain.MsgCliYearUntil), *s.YearTo))
	}
	if s.Note != "" {
		extras = append(extras, s.Note)
	}
	if len(extras) == 0 {
		return s.Designation
	}
	return s.Designation + " (" + joinParts(extras) + ")"
}

// sourceDisplay — источник данных записи для строки карточки:
// «тип: название (год) — код [заметка места]»; список лиц и ссылок
// опускается — карточка однострочна, полный состав — REST-карточка.
func sourceDisplay(nm names, s service.CardSource) string {
	head := nm.SourceTypeName(s.Type) + ": " + s.Title
	if s.Year != nil {
		head += fmt.Sprintf(" (%d)", *s.Year)
	}
	head += " — " + s.Code
	if s.Note != "" {
		head += " [" + s.Note + "]"
	}
	return head
}

// valueWithConditions — значение параметра с единицей и условиями
// («: » перед значением — строка группы карточки); условия — в скобках,
// всё — по локали (этап 8.4 — инженерные приставки).
func valueWithConditions(nm names, v service.CardValue, snap *catalog.Snapshot) string {
	return ": " + valueString(nm, v, snap)
}

// valueString — «голое» значение параметра с единицей и условиями
// (используется и ячейками мини-матрицы группы типа).
func valueString(nm names, v service.CardValue, snap *catalog.Snapshot) string {
	value := ""
	switch {
	case v.Exact != nil:
		value = nm.FormatValue(v.Unit, *v.Exact)
	case v.Min != nil && v.Max != nil:
		value = nm.FormatValue(v.Unit, *v.Min) + "–" + nm.FormatValue(v.Unit, *v.Max)
	case v.Min != nil:
		value = nm.msg(domain.MsgCliAtLeast, nm.FormatValue(v.Unit, *v.Min))
	case v.Max != nil:
		value = nm.msg(domain.MsgCliAtMost, nm.FormatValue(v.Unit, *v.Max))
	case v.Text != nil:
		value = *v.Text
	}
	if len(v.Conditions) == 0 {
		return value
	}
	conds := make([]string, 0, len(v.Conditions))
	for _, c := range v.Conditions {
		unit := ""
		if def, ok := snap.Condition(c.Condition); ok && def.Unit != "" {
			unit = " " + nm.UnitSymbol(def.Unit)
		}
		conds = append(conds, fmt.Sprintf("%s=%s%s", c.Condition, i18n.FormatNumber(nm.lang, c.Value), unit))
	}
	return value + nm.msg(domain.MsgCliCondAt, joinParts(conds))
}
