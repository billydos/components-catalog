package service

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
	"github.com/billydos/components-catalog/internal/storage"
)

// CatalogService — операции с каталогом: снимок для UI и валидации,
// импорт (расширение каталога — план 02 §5.4). Экспорт — этап 4
// (реестр форматов наполнения).
type CatalogService struct {
	app *App
}

// Snapshot возвращает отдельную копию актуального каталога. При подготовке
// входа Import изменения вложенных полей не должны затрагивать кэш.
func (s *CatalogService) Snapshot(ctx context.Context) (*catalog.Snapshot, error) {
	snap, err := s.app.cache.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	return snap.Clone(), nil
}

// Import разворачивает Edits по текущей ревизии и применяет каталог
// по коду после проверки метасхемы
// (ApplyCatalog: вставка новой строки либо обновление полей; enum-значения,
// наборы условий и применимость параметров/атрибутов к классам замещаются
// целиком по строке; незаданные (нулевые) sort_order и пустые градации
// priority существующих строк сохраняются из снимка; привязки систем
// и правил к классам — только добавление; непустой список проблем — отказ
// целиком). Изменение не должно нарушать проверку сохранённых значений
// записей и исполнений. Возвращает true,
// если каталог изменился: запись и инкремент catalog_revision атомарны
// в той же транзакции, повторный импорт идентичного каталога ничего
// не пишет и ревизию не двигает (идемпотентность, как Skipped у записей
// и определений источников). Вердикт «нет изменений» перепроверяется
// свежей ревизией: параллельный писатель между чтением снимка и решением
// не даёт устаревшего пропуска. При конфликте ревизий повторяем слияние
// с исходным входом. Правило импорта (D14, D15): при создании кода
// и замене названия требуется name.en (CheckImportNames). Полноту
// названий при сидировании проверяет тест.
func (s *CatalogService) Import(ctx context.Context, in catalog.Input) (bool, error) {
	return s.ImportWithOptions(ctx, in, CatalogImportOptions{})
}

// CatalogWarning описывает подтверждённое изменение смысла сохранённых значений.
type CatalogWarning = catalog.Problem

// CatalogImportOptions задаёт параметры одного импорта. По умолчанию
// изменение подразумеваемых условий и единиц требует подтверждения.
type CatalogImportOptions struct {
	// Force разрешает только смену подразумеваемых условий и единиц
	// без пересчёта значений. Все проверки валидации сохраняются.
	Force bool
	// OnWarning вызывается синхронно после успешной фиксации каталога
	// для каждого предупреждения. При nil уведомления отключены.
	OnWarning func(CatalogWarning)
}

// ImportWithOptions применяет каталог как Import с явными параметрами.
// При отказе или отсутствии изменений возвращает false.
func (svc *CatalogService) ImportWithOptions(ctx context.Context, in catalog.Input, opts CatalogImportOptions) (bool, error) {
	return svc.importCatalog(ctx, in, catalogImportFill, opts)
}

// catalogImportMode — режим импорта каталога: применяется ли правило
// названий.
type catalogImportMode int

const (
	// catalogImportFill — импорт файла наполнения: проверяем name.en.
	catalogImportFill catalogImportMode = iota
	// catalogImportSeed — сидирование пустой базы: правило названий не
	// действует (сид несёт названия всех своих кодов).
	catalogImportSeed
)

// prepareCatalog проверяет исходный вход до добавления пустых групп
// для удаления названий выбывших enum-значений. Ошибки метасхемы
// предшествуют проверке обязательных названий.
func prepareCatalog(cur *catalog.Snapshot, in catalog.Input, mode catalogImportMode) (*catalog.Snapshot, catalog.Input, []catalog.Problem) {
	in, problems := catalog.ResolveEdits(cur, in)
	if len(problems) > 0 {
		return cur, in, problems
	}
	out, problems := catalog.ApplyCatalog(cur, in)
	if len(problems) == 0 && mode == catalogImportFill {
		problems = catalog.CheckImportNames(cur, in)
	}
	return out, in, problems
}

// importCatalog — общий путь импорта каталога (режимы — catalogImportMode).
func (s *CatalogService) importCatalog(ctx context.Context, in catalog.Input, mode catalogImportMode, opts CatalogImportOptions) (bool, error) {
	for {
		cur, err := s.app.cache.Snapshot(ctx)
		if err != nil {
			return false, err
		}
		if mode == catalogImportSeed && len(cur.Kinds) != 0 {
			return false, nil
		}
		out, resolved, problems := prepareCatalog(cur, in, mode)
		if len(problems) > 0 {
			return false, problems[0].Err()
		}
		if catalog.RowsEqual(cur, out) {
			rev, err := s.app.db.CatalogRevision(ctx)
			if err != nil {
				return false, err
			}
			if rev == cur.Revision {
				return false, nil
			}
			continue
		}
		changed, err := s.writeCatalog(ctx, cur, out, catalog.FillDefaults(cur, resolved), opts)
		if err != nil {
			return false, err
		}
		s.app.cache.Invalidate()
		if changed {
			return true, nil
		}
	}
}

// writeCatalog проверяет ревизию первым оператором транзакции. При конфликте
// освобождает соединение до повторного чтения снимка (важно для SQLite).
func (s *CatalogService) writeCatalog(ctx context.Context, cur, out *catalog.Snapshot, filled catalog.Input, opts CatalogImportOptions) (bool, error) {
	tx, err := s.app.db.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback() //nolint:errcheck — откат нефиксированной транзакции
	ok, err := tx.TryBumpCatalogRevision(ctx, cur.Revision)
	if err != nil || !ok {
		return false, err
	}
	problems, warnings, err := checkStoredValues(ctx, tx, cur, out, opts)
	if err != nil {
		return false, err
	}
	if len(problems) > 0 {
		return false, problems[0].Err()
	}
	if err := tx.WriteCatalog(ctx, filled); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	opts.notify(warnings)
	return true, nil
}

// Search выполняет поиск: подстрока обозначения, фильтр по набору id
// (пересечение с прочими фильтрами; без сортировки — порядок передачи
// id), фильтры полей/атрибутов/параметров (применимость к классу
// запроса — D7, ошибки валидации запроса), сортировка с финальным
// (kind, designation), колонки значений (пакетная проекция
// значений параметров/атрибутов в строки выдачи), пагинация
// (limit ≤ 200); вариантные параметрические фильтры применяются
// в пределах одного исполнения
// (docs/plan/04-module-functionality.md §1.1).
func (s *DeviceService) Search(ctx context.Context, q SearchQuery) (SearchPage, error) {
	view, err := s.app.ReadView(ctx)
	if err != nil {
		return SearchPage{}, err
	}
	defer view.Close()
	return view.Search(ctx, q)
}

// Search читает страницу, поля и колонки значений по одному снимку базы.
func (rv *ReadView) Search(ctx context.Context, q SearchQuery) (SearchPage, error) {
	snap := rv.Snapshot
	req, err := buildSearchRequest(snap, q)
	if err != nil {
		return SearchPage{}, err
	}
	rows, total, err := rv.tx.Search(ctx, req)
	if err != nil {
		return SearchPage{}, err
	}
	page := SearchPage{
		Items:  make([]SearchItem, 0, len(rows)),
		Total:  total,
		Limit:  req.Limit,
		Offset: req.Offset,
	}
	for _, r := range rows {
		item := SearchItem{
			ID:          r.ID,
			Kind:        domain.Kind(r.Kind),
			System:      domain.System(r.System),
			Designation: r.Designation,
		}
		for _, f := range r.Fields {
			if f.Text != nil {
				item.Fields = append(item.Fields, domain.TextField(f.Name, *f.Text))
			} else if f.Num != nil {
				item.Fields = append(item.Fields, domain.NumField(f.Name, *f.Num))
			}
		}
		page.Items = append(page.Items, item)
	}
	if len(q.Values) > 0 && len(page.Items) > 0 {
		if err := rv.attachSearchValues(ctx, q.Values, page.Items); err != nil {
			return SearchPage{}, err
		}
	}
	return page, nil
}

// attachSearchValues — пакетная проекция колонок значений в строки
// страницы: одним чтением по id страницы × запрошенные коды (без сборки
// карточек целиком) в транзакции страницы.
func (rv *ReadView) attachSearchValues(ctx context.Context,
	cols []ValueColumn, items []SearchItem) error {
	ids := make([]int64, len(items))
	for i := range items {
		ids[i] = items[i].ID
	}
	paramCodes := make([]string, 0, len(cols))
	attrCodes := make([]string, 0, len(cols))
	for _, col := range cols {
		if col.Attr {
			attrCodes = append(attrCodes, col.Code)
		} else {
			paramCodes = append(paramCodes, col.Code)
		}
	}
	tx := rv.tx
	var err error
	var values map[int64][]storage.ValueRow
	if len(paramCodes) > 0 {
		if values, err = tx.LoadValuesByIDsCodes(ctx, ids, paramCodes); err != nil {
			return err
		}
	}
	var attrs map[int64][]storage.AttrRow
	// variantAttrsByDevice — атрибуты исполнений колонок attr.<код>,
	// сгруппированные по записи в порядке исполнений.
	var variantAttrsByDevice map[int64][]storage.AttrRow
	if len(attrCodes) > 0 {
		if attrs, err = tx.LoadAttributesByIDsCodes(ctx, ids, attrCodes); err != nil {
			return err
		}
		variants, err := tx.LoadVariantsByIDs(ctx, ids)
		if err != nil {
			return err
		}
		variantIDs := make([]int64, 0, len(variants)*2)
		for _, rows := range variants {
			for _, v := range rows {
				variantIDs = append(variantIDs, v.ID)
			}
		}
		variantAttrs, err := tx.LoadVariantAttributesByIDsCodes(ctx, variantIDs, attrCodes)
		if err != nil {
			return err
		}
		variantAttrsByDevice = make(map[int64][]storage.AttrRow, len(variants))
		for devID, rows := range variants {
			for _, v := range rows {
				variantAttrsByDevice[devID] = append(variantAttrsByDevice[devID], variantAttrs[v.ID]...)
			}
		}
	}
	for i := range items {
		items[i].Values = projectSearchValues(rv.Snapshot, cols, values[items[i].ID],
			attrs[items[i].ID], variantAttrsByDevice[items[i].ID])
	}
	return nil
}

// projectSearchValues собирает значения запрошенных колонок одной записи
// в порядке запроса (нет значения — нет элемента). Правило выбора значения
// при нескольких строках у записи (данные типа + исполнения, повторные
// строки) — paramSearchValue; атрибут — attrSearchValue: значение записи,
// при его отсутствии — атрибуты исполнений.
func projectSearchValues(snap *catalog.Snapshot, cols []ValueColumn,
	values []storage.ValueRow, attrs, variantAttrs []storage.AttrRow) []SearchValue {
	out := make([]SearchValue, 0, len(cols))
	for _, col := range cols {
		if col.Attr {
			if v, ok := attrSearchValue(col, snap, attrs, variantAttrs); ok {
				out = append(out, v)
			}
			continue
		}
		def, ok := snap.Parameter(col.Code)
		if !ok {
			continue // неизвестные каталогу не проектируются (снимок един с валидацией)
		}
		var rows []storage.ValueRow
		for _, vr := range values {
			if vr.Value.Parameter == col.Code {
				rows = append(rows, vr)
			}
		}
		if len(rows) == 0 {
			continue
		}
		out = append(out, SearchValue{Column: col, Value: paramSearchValue(def, rows)})
	}
	return out
}

// paramSearchValue — значение параметра записи для колонки: единственная
// строка — как есть, с условиями измерения (тултип карточки); несколько —
// численные агрегируются границами MIN/MAX (семантика фасетов
// и сортировки: нижняя — MIN нижних границ строк, верхняя — MAX
// верхних, точное значение участвует в обеих), текстовые/enum — данные
// типа поверх исполнений (порядок строк: тип в целом, затем исполнения),
// среди уровня — первая строка; у агрегата смешанного происхождения
// условия не показываются.
func paramSearchValue(def *catalog.ParameterDef, rows []storage.ValueRow) CardValue {
	if !def.ValueType.Numeric() {
		for _, vr := range rows {
			if vr.VariantID == nil && vr.Value.Text != nil {
				return cardValueOf(def, vr)
			}
		}
		for _, vr := range rows {
			if vr.Value.Text != nil {
				return cardValueOf(def, vr)
			}
		}
		return CardValue{}
	}
	if len(rows) == 1 {
		return cardValueOf(def, rows[0])
	}
	v := CardValue{Parameter: def.Code, Unit: def.Unit}
	for _, vr := range rows {
		if lower := coalesceLower(vr.Value); lower != nil && (v.Min == nil || *lower < *v.Min) {
			v.Min = lower
		}
		if upper := coalesceUpper(vr.Value); upper != nil && (v.Max == nil || *upper > *v.Max) {
			v.Max = upper
		}
	}
	return v
}

// coalesceLower — нижняя граница строки значений: value_min, точное
// значение либо единственная верхняя (правило выбора значения).
func coalesceLower(v storage.ParamValue) *float64 {
	if v.Min != nil {
		return v.Min
	}
	if v.Exact != nil {
		return v.Exact
	}
	return v.Max
}

// coalesceUpper — верхняя граница: value_max, точное значение либо
// единственная нижняя.
func coalesceUpper(v storage.ParamValue) *float64 {
	if v.Max != nil {
		return v.Max
	}
	if v.Exact != nil {
		return v.Exact
	}
	return v.Min
}

// cardValueOf — значение строки параметра формы CardValue (единица —
// из определения параметра, условия — строки).
func cardValueOf(def *catalog.ParameterDef, vr storage.ValueRow) CardValue {
	return CardValue{
		Parameter:  vr.Value.Parameter,
		Unit:       def.Unit,
		Exact:      vr.Value.Exact,
		Min:        vr.Value.Min,
		Max:        vr.Value.Max,
		Text:       vr.Value.Text,
		Conditions: condsFromStorage(vr.Value.Conditions),
	}
}

// attrSearchValue — значение атрибута для колонки: значение записи,
// при его отсутствии — атрибуты исполнений (текстовые/enum — различные
// значения исполнений одной строкой через «; » в порядке исполнений;
// text_list — заметки одной строкой через «; »; int/number — агрегат
// границ MIN/MAX по исполнениям; логические отвергаются валидацией
// запроса); name/unit — из определения. Локализуемые (ltext, ltext_list,
// D14): варианты по языкам — значение на язык (Localized; элементы
// списков и значения исполнений — через «; »), текст без объявленного
// языка — в Text; выбор варианта по локали — транспорт.
func attrSearchValue(col ValueColumn, snap *catalog.Snapshot, attrs, variantAttrs []storage.AttrRow) (SearchValue, bool) {
	def, ok := snap.Attribute(col.Code)
	if !ok {
		return SearchValue{}, false
	}
	var rows []storage.AttrRow
	recordLevel := false
	for _, a := range attrs {
		if a.Attribute == col.Code {
			rows, recordLevel = []storage.AttrRow{a}, true
			break
		}
	}
	if !recordLevel {
		for _, a := range variantAttrs {
			if a.Attribute == col.Code {
				rows = append(rows, a)
			}
		}
	}
	if len(rows) == 0 {
		return SearchValue{}, false
	}
	if def.Type == catalog.AttrInt || def.Type == catalog.AttrNumber {
		v := CardValue{Parameter: col.Code, Unit: def.Unit}
		if recordLevel {
			v.Exact = rows[0].Num
			if v.Exact == nil {
				return SearchValue{}, false // численного значения нет — элемента нет
			}
			return SearchValue{Column: col, Value: v}, true
		}
		for _, r := range rows {
			if r.Num != nil {
				if v.Min == nil || *r.Num < *v.Min {
					v.Min = r.Num
				}
				if v.Max == nil || *r.Num > *v.Max {
					v.Max = r.Num
				}
			}
		}
		if v.Min == nil && v.Max == nil {
			return SearchValue{}, false // численных строк нет — элемента нет
		}
		return SearchValue{Column: col, Value: v}, true
	}
	v := CardValue{Parameter: col.Code, Unit: def.Unit}
	var plain []string
	seen := make(map[string]bool, len(rows))
	langSeen := make(map[string]map[string]bool)
	langParts := make(map[string][]string)
	for _, r := range rows {
		for _, lv := range r.Localized {
			if langSeen[lv.Lang] == nil {
				langSeen[lv.Lang] = make(map[string]bool, len(lv.Texts))
			}
			for _, s := range lv.Texts {
				if !langSeen[lv.Lang][s] {
					langSeen[lv.Lang][s] = true
					langParts[lv.Lang] = append(langParts[lv.Lang], s)
				}
			}
		}
		texts := r.Texts
		if !def.Type.List() && r.Text != nil {
			texts = []string{*r.Text}
		}
		for _, s := range texts {
			if !seen[s] {
				seen[s] = true
				plain = append(plain, s)
			}
		}
	}
	if len(langParts) > 0 {
		v.Localized = make([]catalog.LocalizedText, 0, len(langParts))
		for _, lang := range slices.Sorted(maps.Keys(langParts)) {
			joined := strings.Join(langParts[lang], "; ")
			v.Localized = append(v.Localized, catalog.LocalizedText{Lang: lang, Text: &joined})
		}
	}
	if len(plain) > 0 {
		joined := strings.Join(plain, "; ")
		v.Text = &joined
	}
	if v.Text == nil && v.Localized == nil {
		return SearchValue{}, false // текстов нет — элемента нет
	}
	result := SearchValue{Column: col, Value: v}
	if len(rows) > 1 && def.Type.Localizable() {
		result.VariantAttributes = make([]CardAttribute, 0, len(rows))
		for _, row := range rows {
			result.VariantAttributes = append(result.VariantAttributes, cardAttribute(def.Type, row))
		}
	}
	return result, true
}

// ValidateSearch проверяет поисковый запрос по каталогу (класс, система,
// фильтры атрибутов/параметров и их применимость) без обращения к БД:
// условное кэширование транспорта (304 по ETag) обязано отвечать
// невалидному запросу 400 до отсечения — валидация дешевле выполнения.
func (s *DeviceService) ValidateSearch(ctx context.Context, q SearchQuery) error {
	snap, err := s.app.cache.Snapshot(ctx)
	if err != nil {
		return err
	}
	_, err = buildSearchRequest(snap, q)
	return err
}

// ValidateSearch проверяет фильтры по каталогу текущей транзакции до проверки ETag.
func (rv *ReadView) ValidateSearch(q SearchQuery) error {
	_, err := buildSearchRequest(rv.Snapshot, q)
	return err
}

// buildSearchRequest валидирует запрос по каталогу и собирает транспортный
// запрос хранилища.
func buildSearchRequest(snap *catalog.Snapshot, q SearchQuery) (storage.SearchRequest, error) {
	req := storage.SearchRequest{
		Kind:   string(q.Kind),
		System: string(q.System),
		Query:  normalizeQuery(q.Query),
		Limit:  q.Limit,
		Offset: q.Offset,
	}
	if req.Limit <= 0 {
		req.Limit = SearchDefaultLimit
	}
	if req.Limit > SearchLimitMax {
		req.Limit = SearchLimitMax
	}
	if req.Offset < 0 {
		req.Offset = 0
	}
	if len(q.IDs) > SearchIDsMax {
		return req, domain.NewErrorf(domain.CodeValidationFailed,
			domain.MsgSvcSearchIDMax, SearchIDsMax)
	}
	seenIDs := make(map[int64]struct{}, len(q.IDs))
	for _, id := range q.IDs {
		if id < 1 {
			return req, domain.NewErrorf(domain.CodeValidationFailed,
				domain.MsgSvcSearchIDPositive, id)
		}
		if _, dup := seenIDs[id]; dup {
			return req, domain.NewErrorf(domain.CodeValidationFailed,
				domain.MsgSvcSearchIDDuplicate, id)
		}
		seenIDs[id] = struct{}{}
	}
	req.IDs = q.IDs
	if q.Kind != "" {
		if _, ok := snap.Kind(q.Kind); !ok {
			return req, domain.NewErrorf(domain.CodeValidationFailed, domain.MsgKindUnknown, string(q.Kind))
		}
	}
	if q.System != "" {
		if _, ok := snap.System(q.System); !ok {
			return req, domain.NewErrorf(domain.CodeValidationFailed, domain.MsgSystemUnknown, string(q.System))
		}
	}
	for _, f := range q.Fields {
		if f.Field == "" {
			return req, domain.NewErrorf(domain.CodeValidationFailed, domain.MsgSvcFilterFieldMissing)
		}
		if !domain.KnownDesignationField(f.Field) {
			return req, domain.NewErrorf(domain.CodeValidationFailed, domain.MsgSvcSearchFieldUnknown, f.Field)
		}
		if err := knownFilterOp(f.Op); err != nil {
			return req, err
		}
		// Мультивыбор словарного поля: набор Texts — семантика
		// ИЛИ внутри одного фильтра; дубликат значения набора — ошибка
		// валидации (как у набора id). Транспорты канонизируют значения
		// к кодам словаря до сервисного слоя; набор приоритетнее
		// одиночного Text.
		seenTexts := make(map[string]struct{}, len(f.Texts))
		for _, v := range f.Texts {
			if _, dup := seenTexts[v]; dup {
				return req, domain.NewErrorf(domain.CodeValidationFailed,
					domain.MsgSvcSearchValueDuplicate, f.Field, v)
			}
			seenTexts[v] = struct{}{}
		}
		req.Fields = append(req.Fields, storage.FieldCond{
			Field: f.Field, Text: f.Text, Texts: f.Texts, Num: f.Num,
			HasNum: f.HasNum, Op: storage.FilterOp(f.Op),
		})
	}
	for _, a := range q.Attributes {
		def, ok := snap.Attribute(a.Attribute)
		if !ok {
			return req, domain.NewErrorf(domain.CodeUnknownAttribute, domain.MsgEngineAttrUnknown, a.Attribute)
		}
		if q.Kind != "" && !def.AppliesTo(q.Kind) {
			return req, domain.NewErrorf(domain.CodeAttributeNotApplicable, domain.MsgEngineAttrNotApplicable, a.Attribute, string(q.Kind))
		}
		cond := storage.AttrCond{Code: a.Attribute, Text: a.Text, Num: a.Num, HasNum: a.HasNum, Op: storage.FilterOp(a.Op)}
		if err := knownFilterOp(a.Op); err != nil {
			return req, err
		}
		switch def.Type {
		case catalog.AttrText, catalog.AttrTextList, catalog.AttrLText, catalog.AttrLTextList, catalog.AttrEnum:
			// Локализуемые (ltext, ltext_list) фильтруются текстом любого
			// языка (D14): хранилище сравнивает text_value всех строк кода.
			if a.HasNum {
				return req, domain.NewErrorf(domain.CodeValidationFailed, domain.MsgSvcFilterAttrText, a.Attribute)
			}
		case catalog.AttrBool:
			// Хранилище фильтрует num_value/text_value, у логических
			// атрибутов обе всегда NULL — фильтр молча давал бы пустой
			// результат; отвергается здесь, а не только в транспорте.
			return req, domain.NewErrorf(domain.CodeValidationFailed, domain.MsgSvcFilterAttrBool, a.Attribute)
		default:
			if !a.HasNum {
				return req, domain.NewErrorf(domain.CodeValidationFailed, domain.MsgSvcFilterAttrNumber, a.Attribute)
			}
		}
		req.Attrs = append(req.Attrs, cond)
	}
	for _, p := range q.Parameters {
		def, ok := snap.Parameter(p.Parameter)
		if !ok {
			return req, domain.NewErrorf(domain.CodeUnknownParameter, domain.MsgEngineParamUnknown, p.Parameter)
		}
		if q.Kind != "" && !def.AppliesTo(q.Kind) {
			return req, domain.NewErrorf(domain.CodeParameterNotApplicable, domain.MsgEngineParamNotApplicable, p.Parameter, string(q.Kind))
		}
		hasNum := p.Min != nil || p.Max != nil || p.Exact != nil
		hasText := p.Text != ""
		if !hasNum && !hasText {
			return req, domain.NewErrorf(domain.CodeValidationFailed, domain.MsgSvcFilterParamSet, p.Parameter)
		}
		cond := storage.ParamCond{Code: p.Parameter, Text: p.Text, HasText: hasText}
		if def.ValueType == catalog.ValueText || def.ValueType == catalog.ValueEnum {
			if hasNum {
				return req, domain.NewErrorf(domain.CodeValidationFailed, domain.MsgSvcFilterParamText, p.Parameter)
			}
		} else if hasText {
			return req, domain.NewErrorf(domain.CodeValidationFailed, domain.MsgSvcFilterParamNumber, p.Parameter)
		}
		if p.Min != nil {
			cond.Min, cond.HasMin = *p.Min, true
		}
		if p.Max != nil {
			cond.Max, cond.HasMax = *p.Max, true
		}
		if p.Exact != nil {
			cond.Exact, cond.HasExact = *p.Exact, true
		}
		req.Params = append(req.Params, cond)
	}
	for _, so := range q.Sort {
		// "designation"/"id" — колонки записи; коды полей разбора —
		// реестр домена (значение передаётся параметром, записи без
		// поля — в конце порядка); коды параметров каталога —
		// только численные и применимые к классу запроса (D7, по образцу
		// параметрических фильтров). Известность ключа проверяется по
		// единому реестру — неизвестный не «молча пустой порядок».
		switch {
		case so.Key == "designation" || so.Key == "id":
		case so.Param:
			def, ok := snap.Parameter(so.Key)
			if !ok {
				return req, domain.NewErrorf(domain.CodeUnknownParameter, domain.MsgEngineParamUnknown, so.Key)
			}
			if q.Kind != "" && !def.AppliesTo(q.Kind) {
				return req, domain.NewErrorf(domain.CodeParameterNotApplicable,
					domain.MsgEngineParamNotApplicable, so.Key, string(q.Kind))
			}
			if !def.ValueType.Numeric() {
				return req, domain.NewErrorf(domain.CodeValidationFailed,
					domain.MsgSvcSortParamNumber, so.Key)
			}
		default:
			if !domain.KnownDesignationField(so.Key) {
				return req, domain.NewErrorf(domain.CodeValidationFailed, domain.MsgSvcSearchFieldUnknown, so.Key)
			}
		}
		req.Sorts = append(req.Sorts, storage.SortKey{Key: so.Key, Numeric: so.Numeric, Param: so.Param, Desc: so.Desc})
	}
	// Колонки значений: известность и применимость кодов — по
	// снимку, по образцу фильтров (в единую точку валидации — их тексты
	// не дублируются); логические атрибуты формы CardValue не имеют —
	// 400, как у фильтров; дубликат кода и потолок набора — как у набора
	// id. В storage-запрос колонки не входят — это проекция ответа.
	if len(q.Values) > SearchValuesMax {
		return req, domain.NewErrorf(domain.CodeValidationFailed,
			domain.MsgSvcSearchValuesMax, SearchValuesMax)
	}
	seenValues := make(map[string]struct{}, len(q.Values))
	for _, col := range q.Values {
		key := col.String()
		if _, dup := seenValues[key]; dup {
			return req, domain.NewErrorf(domain.CodeValidationFailed,
				domain.MsgSvcSearchValuesDuplicate, key)
		}
		seenValues[key] = struct{}{}
		if col.Attr {
			def, ok := snap.Attribute(col.Code)
			if !ok {
				return req, domain.NewErrorf(domain.CodeUnknownAttribute, domain.MsgEngineAttrUnknown, col.Code)
			}
			if q.Kind != "" && !def.AppliesTo(q.Kind) {
				return req, domain.NewErrorf(domain.CodeAttributeNotApplicable,
					domain.MsgEngineAttrNotApplicable, col.Code, string(q.Kind))
			}
			if def.Type == catalog.AttrBool {
				return req, domain.NewErrorf(domain.CodeValidationFailed,
					domain.MsgSvcValuesBoolAttr, col.Code)
			}
			continue
		}
		def, ok := snap.Parameter(col.Code)
		if !ok {
			return req, domain.NewErrorf(domain.CodeUnknownParameter, domain.MsgEngineParamUnknown, col.Code)
		}
		if q.Kind != "" && !def.AppliesTo(q.Kind) {
			return req, domain.NewErrorf(domain.CodeParameterNotApplicable,
				domain.MsgEngineParamNotApplicable, col.Code, string(q.Kind))
		}
	}
	return req, nil
}

// knownFilterOp — известность операции числового фильтра: пустая —
// «не задана» (трактуется как eq, как и раньше), неизвестная — не
// «молчит как =», а отвергается.
func knownFilterOp(op FilterOp) error {
	switch op {
	case "", OpEq, OpGte, OpLte:
		return nil
	}
	return domain.NewErrorf(domain.CodeValidationFailed, domain.MsgSvcFilterOpUnknown, string(op))
}

// normalizeQuery приводит подстроку поиска к каноническому регистру
// (хранятся канонические обозначения; символы подстановки экранирует
// хранилище — LIKE с ESCAPE переносим).
func normalizeQuery(q string) string {
	return strings.ToUpper(strings.TrimSpace(q))
}
