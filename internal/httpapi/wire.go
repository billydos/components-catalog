package httpapi

import (
	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
	"github.com/billydos/components-catalog/internal/i18n"
	"github.com/billydos/components-catalog/internal/importer"
	"github.com/billydos/components-catalog/internal/service"
)

// Модели провода (wire): JSON-представление ответов /api/v1. Ключи —
// snake_case, как в формате наполнения (коды и колонки каталога);
// контракт закреплён api/openapi.en.yaml и тестами. Отображаемые поля
// (name, kind_name, system_name, unit name/symbol, description) —
// названия объектов каталога из данных снимка по локали запроса (D15);
// кодовые поля всегда канонические.

// fieldJSON — поле разбора обозначения: текстовое либо числовое.
type fieldJSON struct {
	Name string   `json:"name"`
	Text *string  `json:"text,omitempty"`
	Num  *float64 `json:"num,omitempty"`
}

func fieldToJSON(f domain.Field) fieldJSON {
	out := fieldJSON{Name: f.Name}
	if f.IsNum {
		num := f.Num
		out.Num = &num
		return out
	}
	text := f.Text
	out.Text = &text
	return out
}

func fieldsToJSON(fields []domain.Field) []fieldJSON {
	out := make([]fieldJSON, 0, len(fields))
	for _, f := range fields {
		out = append(out, fieldToJSON(f))
	}
	return out
}

// cardAttrJSON — значение атрибута карточки (texts — список заметок
// атрибута типа text_list либо ltext_list). Локализуемые атрибуты (ltext,
// ltext_list, D14): text/texts — вариант по локали запроса (запрошенный
// язык → en → первый доступный), lang — язык фактически отданного текста
// (заданный при вводе либо определённый по алфавиту для значения без
// языка; отсутствует, если язык не определён либо атрибут не
// локализуемый), text_langs — все варианты: «код языка → строка» (ltext)
// либо «код языка → массив строк» (ltext_list). value_name — название
// enum-значения по локали (text остаётся кодом значения; поле только у
// значений с названием).
type cardAttrJSON struct {
	Code      string         `json:"code"`
	Name      string         `json:"name"`
	Text      *string        `json:"text,omitempty"`
	Texts     []string       `json:"texts,omitempty"`
	Lang      string         `json:"lang,omitempty"`
	TextLangs map[string]any `json:"text_langs,omitempty"`
	ValueName string         `json:"value_name,omitempty"`
	Num       *float64       `json:"num,omitempty"`
	Bool      *bool          `json:"bool,omitempty"`
}

// conditionJSON — условие измерения значения.
type conditionJSON struct {
	Condition string  `json:"condition"`
	Value     float64 `json:"value"`
}

// cardValueJSON — значение параметра с условиями; в колонках значений
// поиска — также атрибут (parameter — код атрибута). lang — язык текста
// локализуемого атрибута (как cardAttrJSON.lang).
type cardValueJSON struct {
	Parameter  string          `json:"parameter"`
	Name       string          `json:"name"`
	Unit       string          `json:"unit,omitempty"`
	Exact      *float64        `json:"exact,omitempty"`
	Min        *float64        `json:"min,omitempty"`
	Max        *float64        `json:"max,omitempty"`
	Text       *string         `json:"text,omitempty"`
	Lang       string          `json:"lang,omitempty"`
	Conditions []conditionJSON `json:"conditions,omitempty"`
}

// cardGroupJSON — группа каталога со значениями.
type cardGroupJSON struct {
	Code    string          `json:"code"`
	Section string          `json:"section"`
	Name    string          `json:"name"`
	Values  []cardValueJSON `json:"values"`
}

// cardVariantJSON — исполнение (матрица «номинал × напряжение → габариты»
// собирается группами каталога; attributes — конструктивные признаки
// исполнения, план 03 §7).
type cardVariantJSON struct {
	Label      string          `json:"label"`
	Attributes []cardAttrJSON  `json:"attributes"`
	Groups     []cardGroupJSON `json:"groups"`
}

// cardTypeSiblingJSON — соседняя запись группы типа.
type cardTypeSiblingJSON struct {
	ID          int64  `json:"id"`
	System      string `json:"system"`
	Designation string `json:"designation"`
}

// cardTypeValueJSON — значение параметра одной записи группы типа
// (ячейка мини-матрицы различий).
type cardTypeValueJSON struct {
	Designation string          `json:"designation"`
	Exact       *float64        `json:"exact,omitempty"`
	Min         *float64        `json:"min,omitempty"`
	Max         *float64        `json:"max,omitempty"`
	Text        *string         `json:"text,omitempty"`
	Conditions  []conditionJSON `json:"conditions,omitempty"`
}

// cardTypeDiffJSON — строка мини-матрицы: параметр, значения которого
// различаются между записями группы типа.
type cardTypeDiffJSON struct {
	Parameter string              `json:"parameter"`
	Name      string              `json:"name"`
	Unit      string              `json:"unit,omitempty"`
	Values    []cardTypeValueJSON `json:"values"`
}

// cardTypeGroupJSON — группа типа: одно базовое обозначение, соседние
// записи и различия их данных типа в целом.
type cardTypeGroupJSON struct {
	Base     string                `json:"base"`
	Siblings []cardTypeSiblingJSON `json:"siblings"`
	Diffs    []cardTypeDiffJSON    `json:"diffs"`
}

// linkJSON — ссылка-аналог: исходящая либо встречная.
type linkJSON struct {
	Kind        string `json:"kind"`
	System      string `json:"system"`
	Designation string `json:"designation"`
	Note        string `json:"note,omitempty"`
}

// synonymJSON — историческое название записи (синоним): заметка —
// происхождение имени, годы — период его употребления.
type synonymJSON struct {
	Designation string `json:"designation"`
	Note        string `json:"note,omitempty"`
	YearFrom    *int   `json:"year_from,omitempty"`
	YearTo      *int   `json:"year_to,omitempty"`
}

// cardSourceJSON — источник данных записи: полное библиографическое
// определение и заметка места в источнике. Определение — та же
// wire-форма, что реестр (sourceJSON, конструктор sourceToJSON):
// единая точка json-полей и локализации типа (type_name — sourcetype.
// <код> — D9), карточка добавляет только заметку.
type cardSourceJSON struct {
	sourceJSON
	Note string `json:"note,omitempty"`
}

// cardSourceToJSON — источник карточки: общее wire-представление
// реестра плюс заметка места (type_name — по локали запроса).
func cardSourceToJSON(nm names, src service.CardSource) cardSourceJSON {
	return cardSourceJSON{
		sourceJSON: sourceToJSON(nm, service.SourceInput{
			Code: src.Code, Title: src.Title, Type: src.Type,
			Year: src.Year, Publisher: src.Publisher, Edition: src.Edition,
			ISBN: src.ISBN, Authors: src.Authors, Editors: src.Editors,
			URLs: src.URLs,
		}),
		Note: src.Note,
	}
}

// sourceJSON — определение источника реестра (GET /sources,
// GET /sources/{code}): поля SourceInput; type_name — отображаемое
// название типа по локали — данные каталога, D15 (как cardSourceJSON).
type sourceJSON struct {
	Code      string   `json:"code"`
	Title     string   `json:"title"`
	Type      string   `json:"type"`
	TypeName  string   `json:"type_name"`
	Authors   []string `json:"authors"`
	Editors   []string `json:"editors"`
	Year      *int     `json:"year,omitempty"`
	Publisher string   `json:"publisher,omitempty"`
	Edition   string   `json:"edition,omitempty"`
	ISBN      string   `json:"isbn,omitempty"`
	URLs      []string `json:"urls"`
}

func sourceToJSON(nm names, s service.SourceInput) sourceJSON {
	return sourceJSON{
		Code: s.Code, Title: s.Title, Type: s.Type,
		TypeName: nm.SourceTypeName(s.Type),
		Authors:  nonNilStrings(s.Authors), Editors: nonNilStrings(s.Editors),
		Year: s.Year, Publisher: s.Publisher, Edition: s.Edition, ISBN: s.ISBN,
		URLs: nonNilStrings(s.URLs),
	}
}

// sourcesPageJSON — страница реестра источников с общим числом под
// фильтром q (GET /sources).
type sourcesPageJSON struct {
	Items  []sourceJSON `json:"items"`
	Total  int          `json:"total"`
	Limit  int          `json:"limit"`
	Offset int          `json:"offset"`
}

func sourcesPageToJSON(nm names, p service.SourcesPage) sourcesPageJSON {
	out := sourcesPageJSON{
		Items: make([]sourceJSON, 0, len(p.Items)),
		Total: p.Total, Limit: p.Limit, Offset: p.Offset,
	}
	for _, s := range p.Items {
		out.Items = append(out.Items, sourceToJSON(nm, s))
	}
	return out
}

// sourcesApplyJSON — итог применения POST /sources: фактическое
// изменение реестра (повторное применение без изменений — false).
type sourcesApplyJSON struct {
	Applied bool `json:"applied"`
}

// cardJSON — карточка записи (docs/plan/04-module-functionality.md §2).
type cardJSON struct {
	Version       int64              `json:"version"`
	ID            int64              `json:"id"`
	Kind          string             `json:"kind"`
	KindName      string             `json:"kind_name"`
	System        string             `json:"system"`
	SystemName    string             `json:"system_name"`
	Designation   string             `json:"designation"`
	Fields        []fieldJSON        `json:"fields"`
	Attributes    []cardAttrJSON     `json:"attributes"`
	Groups        []cardGroupJSON    `json:"groups"`
	Variants      []cardVariantJSON  `json:"variants"`
	TypeGroup     *cardTypeGroupJSON `json:"type_group,omitempty"`
	Manufacturers []string           `json:"manufacturers"`
	Analogs       []linkJSON         `json:"analogs"`
	Backlinks     []linkJSON         `json:"backlinks"`
	Synonyms      []synonymJSON      `json:"synonyms"`
	Sources       []cardSourceJSON   `json:"sources"`
}

func cardToJSON(nm names, c *service.Card) cardJSON {
	out := cardJSON{
		ID:            c.ID,
		Version:       c.Version,
		Kind:          string(c.Kind),
		KindName:      nm.KindName(string(c.Kind)),
		System:        string(c.System),
		SystemName:    nm.SystemName(string(c.System)),
		Designation:   c.Designation,
		Fields:        fieldsToJSON(c.Fields),
		Attributes:    make([]cardAttrJSON, 0, len(c.Attributes)),
		Variants:      make([]cardVariantJSON, 0, len(c.Variants)),
		Manufacturers: make([]string, 0, len(c.Manufacturers)),
		Analogs:       make([]linkJSON, 0, len(c.Analogs)),
		Backlinks:     make([]linkJSON, 0, len(c.Backlinks)),
		Synonyms:      make([]synonymJSON, 0, len(c.Synonyms)),
		Sources:       make([]cardSourceJSON, 0, len(c.Sources)),
	}
	out.Attributes = cardAttrsToJSON(nm, c.Attributes)
	out.Groups = groupsToJSON(nm, c.Groups)
	for _, v := range c.Variants {
		out.Variants = append(out.Variants, cardVariantJSON{
			Label:      v.Label,
			Attributes: cardAttrsToJSON(nm, v.Attributes),
			Groups:     groupsToJSON(nm, v.Groups),
		})
	}
	if c.TypeGroup != nil {
		tg := &cardTypeGroupJSON{
			Base:     c.TypeGroup.Base,
			Siblings: make([]cardTypeSiblingJSON, 0, len(c.TypeGroup.Siblings)),
			Diffs:    make([]cardTypeDiffJSON, 0, len(c.TypeGroup.Diffs)),
		}
		for _, s := range c.TypeGroup.Siblings {
			tg.Siblings = append(tg.Siblings, cardTypeSiblingJSON{
				ID: s.ID, System: string(s.System), Designation: s.Designation,
			})
		}
		for _, d := range c.TypeGroup.Diffs {
			dj := cardTypeDiffJSON{
				Parameter: d.Parameter, Name: nm.ParameterName(d.Parameter),
				Unit: d.Unit, Values: make([]cardTypeValueJSON, 0, len(d.Values)),
			}
			for _, v := range d.Values {
				vj := cardTypeValueJSON{Designation: v.Designation,
					Exact: v.Value.Exact, Min: v.Value.Min, Max: v.Value.Max, Text: v.Value.Text}
				for _, cond := range v.Value.Conditions {
					vj.Conditions = append(vj.Conditions, conditionJSON{Condition: cond.Condition, Value: cond.Value})
				}
				dj.Values = append(dj.Values, vj)
			}
			tg.Diffs = append(tg.Diffs, dj)
		}
		out.TypeGroup = tg
	}
	out.Manufacturers = append(out.Manufacturers, c.Manufacturers...)
	for _, l := range c.Analogs {
		out.Analogs = append(out.Analogs, linkToJSON(l))
	}
	for _, l := range c.Backlinks {
		out.Backlinks = append(out.Backlinks, linkToJSON(l))
	}
	for _, s := range c.Synonyms {
		out.Synonyms = append(out.Synonyms, synonymJSON{
			Designation: s.Designation, Note: s.Note, YearFrom: s.YearFrom, YearTo: s.YearTo,
		})
	}
	for _, src := range c.Sources {
		out.Sources = append(out.Sources, cardSourceToJSON(nm, src))
	}
	return out
}

// nonNilStrings — срез без null в JSON (пустой список — []).
func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// cardAttrsToJSON — атрибуты карточки: значение по локали запроса, язык
// текста, все варианты по языкам и название enum-значения.
func cardAttrsToJSON(nm names, attrs []service.CardAttribute) []cardAttrJSON {
	out := make([]cardAttrJSON, 0, len(attrs))
	for _, a := range attrs {
		j := cardAttrJSON{
			Code: a.Code, Name: nm.AttributeName(a.Code), Num: a.Num, Bool: a.Bool,
		}
		res := nm.resolveText(a)
		j.Text, j.Texts, j.Lang, j.TextLangs = res.text, res.texts, res.lang, res.textLangs
		if j.Lang == "" {
			j.Lang = nm.detectedLang(a)
		}
		if a.Localized == nil && a.Text != nil {
			j.ValueName = nm.AttributeValueName(a.Code, *a.Text)
		}
		out = append(out, j)
	}
	return out
}

func groupsToJSON(nm names, groups []service.CardGroup) []cardGroupJSON {
	out := make([]cardGroupJSON, 0, len(groups))
	for _, g := range groups {
		gj := cardGroupJSON{
			Code: g.Code, Section: g.Section, Name: nm.GroupName(g.Code),
			Values: make([]cardValueJSON, 0, len(g.Values)),
		}
		for _, v := range g.Values {
			vj := cardValueJSON{
				Parameter: v.Parameter, Name: nm.ParameterName(v.Parameter),
				Unit:  v.Unit,
				Exact: v.Exact, Min: v.Min, Max: v.Max, Text: v.Text,
			}
			for _, c := range v.Conditions {
				vj.Conditions = append(vj.Conditions, conditionJSON{Condition: c.Condition, Value: c.Value})
			}
			gj.Values = append(gj.Values, vj)
		}
		out = append(out, gj)
	}
	return out
}

func linkToJSON(l service.CardLink) linkJSON {
	return linkJSON{
		Kind: string(l.Kind), System: string(l.System),
		Designation: l.Designation, Note: l.Note,
	}
}

// upsertResponseJSON — итог записи POST/PUT: исход и карточка.
type upsertResponseJSON struct {
	Outcome string   `json:"outcome"`
	Card    cardJSON `json:"card"`
}

// searchItemJSON — строка результатов поиска; values — значения
// запрошенных колонок в порядке запроса, присутствующие у записи
// (нет значения — нет элемента; опущено без колонок в запросе).
type searchItemJSON struct {
	ID          int64           `json:"id"`
	Kind        string          `json:"kind"`
	System      string          `json:"system"`
	Designation string          `json:"designation"`
	Fields      []fieldJSON     `json:"fields"`
	Values      []cardValueJSON `json:"values,omitempty"`
}

// searchPageJSON — страница поиска с общим числом под фильтрами.
type searchPageJSON struct {
	Items  []searchItemJSON `json:"items"`
	Total  int              `json:"total"`
	Limit  int              `json:"limit"`
	Offset int              `json:"offset"`
}

func searchPageToJSON(nm names, cols []service.ValueColumn, p service.SearchPage) searchPageJSON {
	out := searchPageJSON{
		Items: make([]searchItemJSON, 0, len(p.Items)),
		Total: p.Total, Limit: p.Limit, Offset: p.Offset,
	}
	for _, it := range p.Items {
		item := searchItemJSON{
			ID: it.ID, Kind: string(it.Kind), System: string(it.System),
			Designation: it.Designation, Fields: fieldsToJSON(it.Fields),
		}
		for _, v := range it.Values {
			item.Values = append(item.Values, searchValueToJSON(nm, v))
		}
		out.Items = append(out.Items, item)
	}
	return out
}

// searchValueToJSON — элемент колонки значений строки поиска:
// форма CardValue (conditions — только у параметров), name — локаль
// запроса по виду колонки, unit — канонический код единицы. Локализуемый
// атрибут (D14): text — вариант по локали запроса, lang — его язык.
func searchValueToJSON(nm names, v service.SearchValue) cardValueJSON {
	vj := cardValueJSON{
		Parameter: v.Column.Code,
		Name:      nm.ParameterName(v.Column.Code),
		Unit:      v.Value.Unit,
		Exact:     v.Value.Exact, Min: v.Value.Min, Max: v.Value.Max, Text: v.Value.Text,
	}
	if v.Column.Attr {
		vj.Name = nm.AttributeName(v.Column.Code)
		if len(v.VariantAttributes) > 0 {
			vj.Text, vj.Lang = nm.variantText(v.VariantAttributes)
		} else if len(v.Value.Localized) > 0 {
			pick, _ := nm.PickLocalized(v.Value.Localized)
			vj.Text, vj.Lang = pick.Text, pick.Lang
		} else {
			vj.Lang = nm.detectedLang(service.CardAttribute{
				Code: v.Column.Code, Text: v.Value.Text,
			})
		}
	}
	for _, c := range v.Value.Conditions {
		vj.Conditions = append(vj.Conditions, conditionJSON{Condition: c.Condition, Value: c.Value})
	}
	return vj
}

// kindsResponseJSON — GET /kinds.
type kindsResponseJSON struct {
	Kinds []kindDefJSON `json:"kinds"`
}

type kindDefJSON struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// suggestResponseJSON — GET /suggest.
type suggestResponseJSON struct {
	Items []suggestionJSON `json:"items"`
}

type suggestionJSON struct {
	Kind        string `json:"kind"`
	System      string `json:"system"`
	Designation string `json:"designation"`
}

// parseCandidateJSON — кандидат разбора: строгая система, принявшая
// обозначение (порядок автодетекта).
type parseCandidateJSON struct {
	Kind   string `json:"kind"`
	System string `json:"system"`
}

// parseResponseJSON — GET /parse: основной разбор (класс, система,
// каноническое обозначение, поля) и кандидаты строгих систем.
type parseResponseJSON struct {
	Kind        string               `json:"kind"`
	System      string               `json:"system"`
	Designation string               `json:"designation"`
	Fields      []fieldJSON          `json:"fields"`
	Candidates  []parseCandidateJSON `json:"candidates"`
}

func parseToJSON(p domain.ParsedDesignation, candidates []domain.ParsedDesignation) parseResponseJSON {
	out := parseResponseJSON{
		Kind:        string(p.Kind),
		System:      string(p.System),
		Designation: p.Designation,
		Fields:      fieldsToJSON(p.Fields),
		Candidates:  make([]parseCandidateJSON, 0, len(candidates)),
	}
	for _, c := range candidates {
		out.Candidates = append(out.Candidates, parseCandidateJSON{
			Kind: string(c.Kind), System: string(c.System),
		})
	}
	return out
}

// statsJSON — GET /stats: количества по классам, версия схемы, ревизии.
type statsJSON struct {
	SchemaVersion   int            `json:"schema_version"`
	CatalogRevision int64          `json:"catalog_revision"`
	DataRevision    int64          `json:"data_revision"`
	Total           int            `json:"total"`
	Kinds           map[string]int `json:"kinds"`
}

// parameterStatsJSON — GET /stats?kind=: фасетные агрегаты значений
// параметров класса: границы численных параметров для слайдеров
// фильтров и частоты текстовых/enum значений; name — по локали запроса,
// unit — канонический код единицы.
type parameterStatsJSON struct {
	Kind         string              `json:"kind"`
	DataRevision int64               `json:"data_revision"`
	Parameters   []parameterStatJSON `json:"parameters"`
}

type parameterStatJSON struct {
	Parameter string               `json:"parameter"`
	Name      string               `json:"name"`
	Unit      string               `json:"unit,omitempty"`
	Min       *float64             `json:"min,omitempty"`
	Max       *float64             `json:"max,omitempty"`
	Values    []paramValueFreqJSON `json:"values,omitempty"`
}

type paramValueFreqJSON struct {
	Text  string `json:"text"`
	Count int    `json:"count"`
}

func parameterStatsToJSON(nm names, ps service.ParameterStats) parameterStatsJSON {
	out := parameterStatsJSON{
		Kind:         string(ps.Kind),
		DataRevision: ps.DataRevision,
		Parameters:   make([]parameterStatJSON, 0, len(ps.Parameters)),
	}
	for _, p := range ps.Parameters {
		pj := parameterStatJSON{
			Parameter: p.Parameter, Name: nm.ParameterName(p.Parameter),
			Unit: p.Unit, Min: p.Min, Max: p.Max,
		}
		for _, v := range p.Values {
			pj.Values = append(pj.Values, paramValueFreqJSON{Text: v.Text, Count: v.Count})
		}
		out.Parameters = append(out.Parameters, pj)
	}
	return out
}

// changeEventJSON — событие потока изменений (GET /changes): коды
// канонические, отображаемых строк нет — данные для синхронизации
// производных индексов, не UI.
type changeEventJSON struct {
	PreviousDesignation string `json:"previous_designation,omitempty"`
	ID                  int64  `json:"id"`
	Revision            int64  `json:"revision"`
	Op                  string `json:"op"`
	Kind                string `json:"kind"`
	Designation         string `json:"designation"`
	DeviceID            int64  `json:"device_id"`
}

// changesResponseJSON — GET /changes: страница событий (курсор — id
// последнего события) и текущая data_revision; events — всегда массив.
type changesResponseJSON struct {
	Events       []changeEventJSON `json:"events"`
	DataRevision int64             `json:"data_revision"`
}

func changesToJSON(p service.ChangesPage) changesResponseJSON {
	out := changesResponseJSON{
		Events:       make([]changeEventJSON, 0, len(p.Events)),
		DataRevision: p.DataRevision,
	}
	for _, e := range p.Events {
		out.Events = append(out.Events, changeEventJSON{
			ID: e.ID, Revision: e.Revision, Op: string(e.Op),
			Kind: string(e.Kind), Designation: e.Designation, DeviceID: e.DeviceID, PreviousDesignation: e.PreviousDesignation,
		})
	}
	return out
}

// importIssueJSON — проблема прогона импорта (POST /api/v1/import):
// позиция записи в файле (line — строка NDJSON, no — номер записи
// в секции документа; опущены, когда не определены), обозначение записи
// и локализованное сообщение каталога (D9).
type importIssueJSON struct {
	Record  string `json:"record,omitempty"`
	Line    int    `json:"line,omitempty"`
	No      int    `json:"no,omitempty"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// importReportJSON — синхронный отчёт прогона импорта POST /api/v1/import:
// признак контрольного прогона (dry_run), счётчики исходов записей,
// фактическое применение глобальных секций (catalog — каталог, sources —
// реестр источников; повторный импорт без изменений — false) и полный
// список проблем за прогон; issues и warnings всегда содержат массивы.
type importReportJSON struct {
	DryRun         bool              `json:"dry_run"`
	Records        int               `json:"records"`
	Added          int               `json:"added"`
	Updated        int               `json:"updated"`
	Skipped        int               `json:"skipped"`
	Rejected       int               `json:"rejected"`
	CatalogApplied bool              `json:"catalog_applied"`
	SourcesApplied bool              `json:"sources_applied"`
	Issues         []importIssueJSON `json:"issues"`
	Warnings       []importIssueJSON `json:"warnings"`
}

func importReportToJSON(lang i18n.Language, rep *importer.Report) importReportJSON {
	out := importReportJSON{
		DryRun:  rep.DryRun,
		Records: rep.Records, Added: rep.Added, Updated: rep.Updated,
		Skipped: rep.Skipped, Rejected: rep.Rejected, CatalogApplied: rep.CatalogApplied,
		SourcesApplied: rep.SourcesApplied,
		Issues:         importIssuesToJSON(lang, rep.Issues),
		Warnings:       importIssuesToJSON(lang, rep.Warnings),
	}
	return out
}

func importIssuesToJSON(lang i18n.Language, issues []importer.Issue) []importIssueJSON {
	out := make([]importIssueJSON, 0, len(issues))
	for _, iss := range issues {
		// Проблемы с MsgID internal_error — не-доменные ошибки применения
		// (сбой БД в середине прогона) с сырым техническим текстом
		// в аргументах: наружу — фиксированный текст и код internal_error
		// без деталей инфраструктуры (политика writeErr, D9); диагностика —
		// журнал хендлера (handleImport).
		if iss.MsgID == domain.MsgInternalError {
			out = append(out, importIssueJSON{
				Record: iss.Record, Line: iss.Line, No: iss.No,
				Code:    string(domain.CodeInternal),
				Message: i18n.Message(lang, string(domain.MsgApiPanic)),
			})
			continue
		}
		out = append(out, importIssueJSON{
			Record: iss.Record, Line: iss.Line, No: iss.No,
			Code:    string(iss.Code),
			Message: i18n.Message(lang, string(iss.MsgID), iss.Args...),
		})
	}
	return out
}

// Снимок каталога (GET /catalog): ключи повторяют формат наполнения
// (snake_case по колонкам каталожных таблиц — docs/plan/04 §4).

type catalogSnapshotJSON struct {
	Revision     int64                 `json:"revision"`
	Kinds        []kindDefJSON         `json:"kinds"`
	Systems      []systemDefJSON       `json:"systems"`
	SystemKinds  []systemKindRefJSON   `json:"system_kinds"`
	Units        []unitDefJSON         `json:"units"`
	Conditions   []conditionDefJSON    `json:"conditions"`
	Groups       []groupDefJSON        `json:"groups"`
	Parameters   []parameterDefJSON    `json:"parameters"`
	Attributes   []attributeDefJSON    `json:"attributes"`
	Rules        []ruleDefJSON         `json:"rules"`
	KindRules    []kindRuleRefJSON     `json:"kind_rules"`
	Dictionaries fieldDictionariesJSON `json:"dictionaries"`
}

// fieldValueDefJSON — значение словарного поля обозначения: стабильный
// код (значение фильтров и секции fields) и отображаемое название
// по локали запроса.
type fieldValueDefJSON struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// fieldDictionariesJSON — словари значений словарных полей обозначения
// для построения мультивыборных фильтров: material, subclass,
// adjustment — константные реестры internal/domain; category — данные
// каталога (Snapshot.Categories, расширяется импортом; название —
// данные снимка: запрошенный язык → en → код, D15).
type fieldDictionariesJSON struct {
	Material   []fieldValueDefJSON `json:"material"`
	Subclass   []fieldValueDefJSON `json:"subclass"`
	Adjustment []fieldValueDefJSON `json:"adjustment"`
	Category   []fieldValueDefJSON `json:"category"`
}

type systemDefJSON struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type systemKindRefJSON struct {
	System string `json:"system"`
	Kind   string `json:"kind"`
}

type unitDefJSON struct {
	Code   string `json:"code"`
	Name   string `json:"name"`
	Symbol string `json:"symbol"`
}

type conditionDefJSON struct {
	Code          string `json:"code"`
	Name          string `json:"name"`
	Unit          string `json:"unit,omitempty"`
	AllowNegative bool   `json:"allow_negative"`
}

type groupDefJSON struct {
	Code      string `json:"code"`
	Section   string `json:"section"`
	Name      string `json:"name"`
	SortOrder int    `json:"sort_order"`
}

type parameterDefJSON struct {
	Code           string             `json:"code"`
	Group          string             `json:"group"`
	Name           string             `json:"name"`
	Unit           string             `json:"unit,omitempty"`
	ValueType      string             `json:"value_type"`
	Ceiling        *float64           `json:"ceiling,omitempty"`
	AllowNegative  bool               `json:"allow_negative"`
	ValidationRule string             `json:"validation_rule,omitempty"`
	Priority       string             `json:"priority,omitempty"`
	SortOrder      int                `json:"sort_order"`
	IsActive       bool               `json:"is_active"`
	Kinds          []string           `json:"kinds"`
	EnumValues     []string           `json:"enum_values"`
	ValueNames     map[string]string  `json:"value_names,omitempty"`
	ConditionSets  []conditionSetJSON `json:"condition_sets"`
}

type conditionSetJSON struct {
	No    int                    `json:"no"`
	Items []conditionSetItemJSON `json:"items"`
}

type conditionSetItemJSON struct {
	Condition  string   `json:"condition"`
	Mode       string   `json:"mode"`
	FixedValue *float64 `json:"fixed_value,omitempty"`
}

type attributeDefJSON struct {
	Code           string            `json:"code"`
	Name           string            `json:"name"`
	Group          string            `json:"group,omitempty"`
	Type           string            `json:"type"`
	Unit           string            `json:"unit,omitempty"`
	ValidationRule string            `json:"validation_rule,omitempty"`
	SortOrder      int               `json:"sort_order"`
	IsActive       bool              `json:"is_active"`
	Kinds          []string          `json:"kinds"`
	EnumValues     []string          `json:"enum_values"`
	ValueNames     map[string]string `json:"value_names,omitempty"`
}

type ruleDefJSON struct {
	Code        string `json:"code"`
	Description string `json:"description"`
}

type kindRuleRefJSON struct {
	Kind string `json:"kind"`
	Rule string `json:"rule"`
}

func catalogToJSON(nm names, s *catalog.Snapshot) catalogSnapshotJSON {
	out := catalogSnapshotJSON{
		Revision: s.Revision,
		Kinds:    make([]kindDefJSON, 0, len(s.Kinds)),
	}
	for _, k := range s.Kinds {
		out.Kinds = append(out.Kinds, kindDefJSON{
			Code: string(k.Code), Name: nm.KindName(string(k.Code)),
		})
	}
	for _, sys := range s.Systems {
		out.Systems = append(out.Systems, systemDefJSON{
			Code:        string(sys.Code),
			Name:        nm.SystemName(string(sys.Code)),
			Description: nm.SystemDescription(string(sys.Code)),
		})
	}
	for _, ref := range s.SystemKinds {
		out.SystemKinds = append(out.SystemKinds, systemKindRefJSON{
			System: string(ref.System), Kind: string(ref.Kind),
		})
	}
	for _, u := range s.Units {
		out.Units = append(out.Units, unitDefJSON{
			Code:   u.Code,
			Name:   nm.UnitName(u.Code),
			Symbol: nm.UnitSymbol(u.Code),
		})
	}
	for _, c := range s.Conditions {
		out.Conditions = append(out.Conditions, conditionDefJSON{
			Code: c.Code, Name: nm.ConditionName(c.Code),
			Unit: c.Unit, AllowNegative: c.AllowNegative,
		})
	}
	for _, g := range s.Groups {
		out.Groups = append(out.Groups, groupDefJSON{
			Code: g.Code, Section: g.SectionName,
			Name:      nm.GroupName(g.Code),
			SortOrder: g.SortOrder,
		})
	}
	for _, p := range s.Parameters {
		pj := parameterDefJSON{
			Code: p.Code, Group: p.Group, Name: nm.ParameterName(p.Code), Unit: p.Unit,
			ValueType: string(p.ValueType), Ceiling: p.Ceiling, AllowNegative: p.AllowNegative,
			ValidationRule: p.ValidationRule, Priority: string(p.Priority), SortOrder: p.SortOrder,
			IsActive:   p.Active,
			Kinds:      kindsToJSON(p.Kinds),
			EnumValues: make([]string, 0, len(p.EnumValues)),
		}
		pj.EnumValues = append(pj.EnumValues, p.EnumValues...)
		pj.ValueNames = nm.valueNames(false, p.Code, p.EnumValues)
		for _, set := range p.ConditionSets {
			sj := conditionSetJSON{No: set.No, Items: make([]conditionSetItemJSON, 0, len(set.Items))}
			for _, it := range set.Items {
				sj.Items = append(sj.Items, conditionSetItemJSON{
					Condition: it.Condition, Mode: string(it.Mode), FixedValue: it.FixedValue,
				})
			}
			pj.ConditionSets = append(pj.ConditionSets, sj)
		}
		out.Parameters = append(out.Parameters, pj)
	}
	for _, at := range s.Attributes {
		aj := attributeDefJSON{
			Code: at.Code, Name: nm.AttributeName(at.Code), Group: at.GroupName, Type: string(at.Type),
			Unit: at.Unit, ValidationRule: at.ValidationRule, SortOrder: at.SortOrder,
			IsActive: at.Active, Kinds: kindsToJSON(at.Kinds),
			EnumValues: make([]string, 0, len(at.EnumValues)),
		}
		aj.EnumValues = append(aj.EnumValues, at.EnumValues...)
		aj.ValueNames = nm.valueNames(true, at.Code, at.EnumValues)
		out.Attributes = append(out.Attributes, aj)
	}
	for _, rl := range s.Rules {
		out.Rules = append(out.Rules, ruleDefJSON{
			Code: rl.Code, Description: nm.RuleDescription(rl.Code),
		})
	}
	for _, kr := range s.KindRules {
		out.KindRules = append(out.KindRules, kindRuleRefJSON{Kind: string(kr.Kind), Rule: kr.Rule})
	}
	// Словари значений полей обозначения: порядок кодов —
	// стабильный порядок реестров домена и строк снимка.
	dicts := fieldDictionariesJSON{
		Material:   make([]fieldValueDefJSON, 0, len(domain.Materials())),
		Subclass:   make([]fieldValueDefJSON, 0, len(domain.Subclasses())),
		Adjustment: make([]fieldValueDefJSON, 0, len(domain.Adjustments())),
		Category:   make([]fieldValueDefJSON, 0, len(s.Categories)),
	}
	for _, m := range domain.Materials() {
		dicts.Material = append(dicts.Material, fieldValueDefJSON{
			Code: m.Code, Name: nm.MaterialName(m.Code),
		})
	}
	for _, sc := range domain.Subclasses() {
		dicts.Subclass = append(dicts.Subclass, fieldValueDefJSON{
			Code: sc.Code, Name: nm.SubclassName(sc.Code),
		})
	}
	for _, a := range domain.Adjustments() {
		dicts.Adjustment = append(dicts.Adjustment, fieldValueDefJSON{
			Code: a.Code, Name: nm.AdjustmentName(a.Code),
		})
	}
	for _, c := range s.Categories {
		dicts.Category = append(dicts.Category, fieldValueDefJSON{
			Code: c.Code, Name: nm.CategoryName(c.Code),
		})
	}
	out.Dictionaries = dicts
	return out
}

func kindsToJSON(kinds []domain.Kind) []string {
	out := make([]string, 0, len(kinds))
	for _, k := range kinds {
		out = append(out, string(k))
	}
	return out
}

// renameResponseJSON сохраняет прежний адрес в том же классе, что и карточка.
type renameResponseJSON struct {
	PreviousDesignation string   `json:"previous_designation"`
	Card                cardJSON `json:"card"`
}
