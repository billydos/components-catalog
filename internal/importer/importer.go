package importer

import (
	"context"
	"io"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
	"github.com/billydos/components-catalog/internal/service"
)

// Importer — импорт/экспорт файлов наполнения поверх сервисного слоя
// приложения (docs/plan/04-module-functionality.md §1.1 ImportService).
type Importer struct {
	app *service.App
}

// New создаёт импортёра над приложением.
func New(app *service.App) *Importer { return &Importer{app: app} }

// Report — итог прогона импорта: счётчики исходов записей и накопленные
// проблемы (Issues-модель: полный список за один прогон).
type Report struct {
	Name           string
	Format         Format
	DryRun         bool
	Records        int // записей в файле (включая отвергнутые)
	Added          int
	Updated        int
	Skipped        int
	Rejected       int  // записи, не применённые из-за проблем
	CatalogApplied bool // каталог изменён и записан секцией catalog файла
	SourcesApplied bool // реестр источников изменён корневой секцией sources
	Issues         []Issue
	Warnings       []Issue // подтверждённые изменения каталога, не влияют на HasIssues
}

// HasIssues сообщает, были ли проблемы прогона.
func (r *Report) HasIssues() bool { return len(r.Issues) > 0 }

// Import импортирует файл наполнения (формат — по расширению имени).
// Жёсткая ошибка (возвращается как error, прогона нет) — только синтаксис
// формата; проблемы формы и значений накапливаются в Report.Issues:
// корректные записи применяются, ошибочные — нет (запись не применяется
// вовсе, частичное применение записи запрещено). Опции:
// WithProgress — колбэк нарастающих счётчиков чтения и применения
// (NDJSON читается построчно, без загрузки файла целиком).
func (m *Importer) Import(ctx context.Context, r io.Reader, name string, dryRun bool,
	opts ...ImportOption) (Report, error) {
	format, err := FormatByFilename(name)
	if err != nil {
		return Report{}, err
	}
	return m.importNamed(ctx, r, name, format, dryRun, false, opts...)
}

// ImportFormat импортирует файл наполнения заданного формата — имя файла
// не участвует (REST: формат согласован заголовком Content-Type;
// встраивание: формат выбран явно). Условное имя отчёта —
// «import.<формат>». Контракт исходов и проблем — как у Import.
func (m *Importer) ImportFormat(ctx context.Context, r io.Reader, format Format,
	dryRun bool, opts ...ImportOption) (Report, error) {
	if !format.Known() {
		return Report{}, domain.NewErrorf(domain.CodeInvalidImportFile,
			domain.MsgImportFormatUnknown, string(format))
	}
	return m.importNamed(ctx, r, "import."+string(format), format, dryRun, false, opts...)
}

// ImportCatalogFile применяет только секцию catalog файла наполнения
// (catalog import): записи в файле не допускаются — для них есть import.
// Смешанный файл отвергается до каких-либо записей в БД: признак «есть
// записи» известен фазе чтения, применение каталога отложено до проверки.
func (m *Importer) ImportCatalogFile(ctx context.Context, r io.Reader, name string,
	dryRun bool, opts ...ImportOption) (Report, error) {
	format, err := FormatByFilename(name)
	if err != nil {
		return Report{}, err
	}
	return m.importNamed(ctx, r, name, format, dryRun, true, opts...)
}

// importNamed — диспетчер форматов: имя — для отчёта (CLI печатает имя
// файла), catalogOnly — режим catalog import.
func (m *Importer) importNamed(ctx context.Context, r io.Reader, name string, format Format,
	dryRun, catalogOnly bool, opts ...ImportOption) (Report, error) {
	o := newImportOptions(opts)
	switch format {
	case FormatNDJSON:
		return m.importNDJSON(ctx, r, name, dryRun, catalogOnly, o)
	default:
		return m.importDocument(ctx, r, name, format, dryRun, catalogOnly, o)
	}
}

// importDocument — jsonc/yaml: документ читается целиком; секция catalog
// планируется до чтения записей (блок catalog предшествует записям,
// использующим вводимые им определения), записи — в порядке файла.
// catalogOnly — режим catalog import: применение каталога отложено до
// проверки отсутствия записей (смешанный файл — отказ до записи в БД).
func (m *Importer) importDocument(ctx context.Context, r io.Reader, name string, format Format,
	dryRun, catalogOnly bool, o *importOptions) (Report, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return Report{}, err
	}
	root, err := parseTree(data, format)
	if err != nil {
		return Report{}, err
	}
	snap, err := m.app.Snapshot(ctx)
	if err != nil {
		return Report{}, err
	}
	rep := Report{Name: name, Format: format, DryRun: dryRun}

	var catTree value
	if root.kind == kindObject {
		if catVal, ok := root.has("catalog"); ok {
			catTree = catVal
		}
	}
	plan, err := m.planCatalog(ctx, catTree, snap, &rep, o)
	if err != nil {
		return rep, err
	}
	var srcTree value
	if root.kind == kindObject {
		if srcVal, ok := root.has("sources"); ok {
			srcTree = srcVal
		}
	}
	doc, issues := ReadDocument(root, plan.read)
	rep.Records = len(doc.Records) + doc.Rejected
	rep.Rejected = doc.Rejected
	o.recordsLoaded(rep.Records)
	// Гейты catalogOnly — до применения чего-либо: записи и секция
	// sources (по присутствию ключа, а не по числу валидных defs —
	// битая форма секции тоже занимает файл данных, не каталог).
	if catalogOnly && rep.Records > 0 {
		rep.Issues = append(rep.Issues, issues...)
		return rep, domain.NewErrorf(domain.CodeInvalidImportFile, domain.MsgImportCatalogRecordsMixed)
	}
	if catalogOnly && srcTree.kind != kindNull {
		return rep, domain.NewErrorf(domain.CodeInvalidImportFile, domain.MsgImportCatalogSourcesMixed)
	}
	readSnap, err := m.commitCatalog(ctx, plan, dryRun, &rep)
	if err != nil {
		return rep, err
	}
	if readSnap != plan.read && !catalog.RowsEqual(plan.read, readSnap) {
		// Конкурентная запись могла помешать применить каталог. Например,
		// в силе осталось старое имя секции.
		doc, issues = ReadDocument(root, readSnap)
		rep.Records = len(doc.Records) + doc.Rejected
		rep.Rejected = doc.Rejected
	}
	rep.Issues = append(rep.Issues, issues...)
	srcPlan := m.planSources(ctx, srcTree, readSnap, &rep)
	if err := m.commitSources(ctx, srcPlan, readSnap, dryRun, &rep); err != nil {
		return rep, err
	}
	m.applyRecords(ctx, doc.Records, readSnap, dryRun, &rep, o, srcPlan.codes)
	if err := m.maintainStats(ctx, dryRun, &rep); err != nil {
		return rep, err
	}
	return rep, nil
}

// importNDJSON — построчное чтение: строки catalog и sources сливаются
// и планируются до первой записи (оба блока предшествуют записям).
// Записи буферизуются и применяются после цикла — файл применяется по
// принципу «всё-или-ничего» на синтаксисе (жёсткая ошибка прерывает
// прогон до применения буфера). catalogOnly — режим catalog import:
// применение каталога отложено до проверки отсутствия записей.
//
// Гейт каталога: ошибка слияния строк catalog и обёртка «catalog +
// соседний ключ» до первой записи портят каталог целиком — он не
// применяется, записи читаются по текущему снимку (как при любой
// проблеме формы секции catalog документа). Строка catalog после
// первой записи отвергается сама по себе: её содержимое отбрасывается
// с проблемой строки, а чистый каталог до неё применяется — план по
// нему уже роздан чтению записей, отмена разнесла бы валидацию и
// запись. Строка sources после первой записи отвергается так же;
// не-массивное значение строки sources (число, строка, объект,
// логическое значение) — проблема строки, портящая блок источников
// целиком: определения не применяются, позднейшая чистая строка блок
// не реабилитирует.
// Строка-обёртка с классовым ключом считается записью (отвергнутой):
// гейт смешанного файла catalog import видит её и отвергает файл до
// применения каталога.
func (m *Importer) importNDJSON(ctx context.Context, r io.Reader, name string,
	dryRun, catalogOnly bool, o *importOptions) (Report, error) {
	snap, err := m.app.Snapshot(ctx)
	if err != nil {
		return Report{}, err
	}
	rep := Report{Name: name, Format: FormatNDJSON, DryRun: dryRun}

	var catTree value
	sc := newNDJSONScanner(r)
	catalogFlushed := false
	catTainted := false // проблема строки catalog: каталог не применяется
	var plan catalogPlan
	var srcItems []value
	sourcesSeen := false // после первой записи строки sources — ошибка порядка
	sourcesTainted := false
	var records []Record
	type pendingLine struct {
		number int
		tree   value
	}
	var pending []pendingLine
	var deferRecords bool
	readRecord := func(snap *catalog.Snapshot, v value, number int) {
		rec, valid, issues := ReadRecordLine(snap, v, number)
		rep.Issues = append(rep.Issues, issues...)
		if valid {
			records = append(records, rec)
		} else {
			rep.Rejected++
		}
	}
	flushCatalog := func() error {
		if catalogFlushed {
			return nil
		}
		catalogFlushed = true
		if catTainted {
			// Ошибка слияния строк catalog: каталог не применяется, записи
			// читаются по текущему снимку и получают собственные проблемы.
			plan = catalogPlan{read: snap}
			return nil
		}
		plan, err = m.planCatalog(ctx, catTree, snap, &rep, o)
		deferRecords = !dryRun && !catalogOnly && plan.changesRecordKeys(snap)
		return err
	}
	for {
		line, number, ok, err := sc.next()
		if err != nil {
			// Ошибка чтения потока (обрыв источника, строка сверх потолка
			// сканера 16 МиБ) — проблема файла, а не инфраструктуры:
			// доменная ошибка invalid_import_file (REST — 400). Номер
			// строки — следующий за последней прочитанной: отказная
			// строка не завершилась.
			return rep, domain.NewErrorf(domain.CodeInvalidImportFile,
				domain.MsgImportNdjsonLineError, number+1, err.Error())
		}
		if !ok {
			break
		}
		v, err := parseLineJSON(line, number)
		if err != nil {
			return rep, err
		}
		if v.kind != kindObject {
			rep.Issues = append(rep.Issues, issuef(number, domain.MsgImportNdjsonLineObject))
			continue
		}
		if catVal, isCat := v.has("catalog"); isCat {
			if catalogFlushed {
				rep.Issues = append(rep.Issues, issuef(number, domain.MsgImportNdjsonCatalogOrder))
				continue
			}
			if len(v.members) != 1 {
				// catalog и соседний ключ в одной строке-обёртке:
				// строка не сливается в каталог, а считается
				// отвергнутой записью (гейт смешанного файла видит
				// её); проблема формы строки каталога портит каталог
				// целиком.
				rep.Issues = append(rep.Issues, issuef(number, domain.MsgImportNdjsonWrapperSingle))
				rep.Records++
				rep.Rejected++
				o.recordRead(number, rep.Records)
				catTainted = true
				continue
			}
			// Строки catalog сливаются до валидации метасхемы; ошибка
			// слияния — проблема строки (строка пропускается, каталог
			// не применяется), жёсткий отказ — только синтаксис.
			merged, err := mergeCatalogTrees(catTree, catVal)
			if err != nil {
				iss := issuef(number, domain.MsgImportCatalogPlain)
				if de, ok := domain.AsError(err); ok {
					iss = issuef(number, de.MsgID, de.Args...)
					iss.Code = de.Code
				}
				rep.Issues = append(rep.Issues, iss)
				catTainted = true
				continue
			}
			catTree = merged
			continue
		}
		if srcVal, isSrc := v.has("sources"); isSrc {
			if sourcesSeen {
				rep.Issues = append(rep.Issues, issuef(number, domain.MsgImportNdjsonSourcesOrder))
				continue
			}
			if len(v.members) != 1 {
				// sources и соседний ключ в одной строке-обёртке:
				// строка считается отвергнутой записью, определения
				// источника не применяются.
				rep.Issues = append(rep.Issues, issuef(number, domain.MsgImportNdjsonWrapperSingle))
				rep.Records++
				rep.Rejected++
				o.recordRead(number, rep.Records)
				sourcesTainted = true
				continue
			}
			// null-строка («sources»: null) — секция не задана, как
			// отсутствующая: присутствием не считается.
			if srcVal.kind == kindNull {
				continue
			}
			// Форма значения проверяется у каждой строки: не-массив
			// (число, строка, объект, bool) не сливается в реестр и не
			// исчезает молча — проблема строки, блок источников
			// не применяется.
			if srcVal.kind != kindArray {
				rep.Issues = append(rep.Issues, issuef(number, domain.MsgImportSourcesArray))
				sourcesTainted = true
				continue
			}
			srcItems = append(srcItems, srcVal)
			continue
		}
		if err := flushCatalog(); err != nil {
			return rep, err
		}
		sourcesSeen = true
		// Если импорт меняет ключи формата, результат проверки каталога
		// при записи определит, по каким именам разобрать строки. Синтаксис
		// проверен выше, поэтому до конца потока запись в БД не нужна.
		if deferRecords {
			pending = append(pending, pendingLine{number: number, tree: v})
		} else {
			readRecord(plan.read, v, number)
		}
		rep.Records++
		o.recordRead(number, rep.Records)
	}
	if err := flushCatalog(); err != nil {
		return rep, err
	}
	// Гейты catalogOnly — до применения каталога (и записей): обе
	// проверки по присутствию, битые формы секций тоже занимают файл
	// данных. Проверяем источники после решения по каталогу, поскольку
	// секция catalog этого же файла могла ввести source_types.
	sourcesPresent := len(srcItems) > 0 || sourcesTainted
	if catalogOnly && rep.Records > 0 {
		return rep, domain.NewErrorf(domain.CodeInvalidImportFile, domain.MsgImportCatalogRecordsMixed)
	}
	if catalogOnly && sourcesPresent {
		return rep, domain.NewErrorf(domain.CodeInvalidImportFile, domain.MsgImportCatalogSourcesMixed)
	}
	readSnap, err := m.commitCatalog(ctx, plan, dryRun, &rep)
	if err != nil {
		return rep, err
	}
	for i := range pending {
		readRecord(readSnap, pending[i].tree, pending[i].number)
		pending[i].tree = value{}
	}
	srcPlan := m.planSources(ctx, mergeSourceItems(srcItems, sourcesTainted), readSnap, &rep)
	if err := m.commitSources(ctx, srcPlan, readSnap, dryRun, &rep); err != nil {
		return rep, err
	}
	m.applyRecords(ctx, records, readSnap, dryRun, &rep, o, srcPlan.codes)
	if err := m.maintainStats(ctx, dryRun, &rep); err != nil {
		return rep, err
	}
	return rep, nil
}

// maintainStats обновляет статистику планировщика после применённой
// записи импорта: составные индексы вариантных параметрических фильтров
// выбираются планами по статистике (план 02 §3/§4). Dry-run и прогон без
// изменений обслуживание не запускают. Отказ — внутренняя ошибка: данные
// импорта уже зафиксированы, статистика — обслуживание, а не часть
// применения записей.
func (m *Importer) maintainStats(ctx context.Context, dryRun bool, rep *Report) error {
	if dryRun || rep.Added == 0 && rep.Updated == 0 {
		return nil
	}
	if err := m.app.MaintainStats(ctx); err != nil {
		return domain.NewErrorf(domain.CodeInternal, domain.MsgInternalError, err.Error())
	}
	return nil
}

// mergeSourceItems собирает дерево корневой секции sources из строк
// NDJSON: массивы определений конкатенируются (слияние структур не
// нужно — это один плоский список); испорченный блок (tainted) —
// пустое дерево, определения не применяются.
func mergeSourceItems(items []value, tainted bool) value {
	if tainted {
		return value{}
	}
	var out value
	for _, v := range items {
		if v.kind == kindNull {
			continue
		}
		if out.kind == kindNull {
			out = v
			continue
		}
		out.items = append(out.items, v.items...)
	}
	return out
}

// mergeCatalogTrees объединяет деревья секции catalog (слияние строк
// NDJSON до валидации метасхемы — docs/plan/04 §4).
func mergeCatalogTrees(a, b value) (value, error) {
	if a.kind == kindNull {
		return b, nil
	}
	if b.kind == kindNull {
		return a, nil
	}
	if a.kind != kindObject || b.kind != kindObject {
		return value{}, domain.NewErrorf(domain.CodeInvalidImportFile, domain.MsgImportCatalogPlain)
	}
	out := a
	for _, m := range b.members {
		existing, has := out.has(m.name)
		if !has {
			out.members = append(out.members, m)
			continue
		}
		if existing.kind != kindArray || m.value.kind != kindArray {
			return value{}, domain.NewErrorf(domain.CodeInvalidImportFile,
				domain.MsgImportNdjsonSubsection, m.name)
		}
		existing.items = append(existing.items, m.value.items...)
		for i := range out.members {
			if out.members[i].name == m.name {
				out.members[i].value = existing
			}
		}
	}
	return out, nil
}

// catalogPlan — прочитанная секция catalog: вход метасхемы и план
// применения. Гейт — проблемы читателя (форма секции) и метасхемы
// отключают применение целиком: частичное применение каталога запрещено.
type catalogPlan struct {
	opts  service.CatalogImportOptions
	in    catalog.Input     // вход метасхемы (применяется при apply)
	read  *catalog.Snapshot // снимок чтения записей (не применяется — текущий)
	apply bool              // вход пригоден к применению
}

// changesRecordKeys проверяет только справочники, по которым читатель
// распознаёт ключи файла. Остальные изменения проверит сервис при записи.
func (plan *catalogPlan) changesRecordKeys(cur *catalog.Snapshot) bool {
	if !plan.apply {
		return false
	}
	out := plan.read
	if len(cur.Kinds) != len(out.Kinds) || len(cur.Systems) != len(out.Systems) || len(cur.Conditions) != len(out.Conditions) {
		return true
	}
	for _, g := range out.Groups {
		if old, ok := cur.Group(g.Code); !ok || old.SectionName != g.SectionName {
			return true
		}
	}
	return false
}

// planCatalog проверяет форму секции, метасхему и совместимость
// с сохранёнными значениями до чтения записей файла.
func (m *Importer) planCatalog(ctx context.Context, tree value, cur *catalog.Snapshot, rep *Report, o *importOptions) (catalogPlan, error) {
	if tree.kind == kindNull {
		return catalogPlan{read: cur}, nil
	}
	in, issues := ReadCatalogSection(tree)
	rep.Issues = append(rep.Issues, issues...)
	opts := service.CatalogImportOptions{Force: o.force}
	// Обычный прогон получает предупреждения только по зафиксированной
	// транзакции. Между планированием и записью данные могли измениться.
	out, probs, warnings, err := m.app.PreviewCatalog(ctx, in, opts)
	if err != nil {
		return catalogPlan{}, err
	}
	if rep.DryRun && len(issues) == 0 {
		for _, w := range warnings {
			rep.addWarning(w)
		}
	}
	for _, p := range probs {
		iss := issuef(0, p.MsgID, p.Args...)
		iss.Code = p.Code
		rep.Issues = append(rep.Issues, iss)
	}
	if len(issues) > 0 {
		return catalogPlan{read: cur}, nil
	}
	return catalogPlan{in: in, read: out, apply: len(probs) == 0, opts: opts}, nil
}

func (rep *Report) addWarning(w service.CatalogWarning) {
	rep.Warnings = append(rep.Warnings, Issue{Code: w.Code, MsgID: w.MsgID, Args: w.Args, Message: w.Message})
}

// commitCatalog применяет план каталога: в dry-run — без записи (снимок
// чтения — гипотетический), иначе — Catalog.Import и свежий снимок БД;
// отчёт отмечает фактическое изменение (повторный импорт идентичного
// каталога — без записи, ревизия не двигается).
func (m *Importer) commitCatalog(ctx context.Context, plan catalogPlan,
	dryRun bool, rep *Report) (*catalog.Snapshot, error) {
	if !plan.apply || dryRun {
		return plan.read, nil
	}
	plan.opts.OnWarning = rep.addWarning
	changed, err := m.app.Services().Catalog.ImportWithOptions(ctx, plan.in, plan.opts)
	if err != nil {
		// После предварительной проверки другой писатель мог добавить
		// несовместимое значение. Это тоже проблема корневого уровня.
		de, ok := domain.AsError(err)
		if !ok || (de.Code != domain.CodeAddConflict && de.Code != domain.CodeValidationFailed && de.Code != domain.CodeInvalidImportFile && de.Code != domain.CodeFixedValueChanged && de.Code != domain.CodeUnitChanged) {
			return nil, err
		}
		iss := issuef(0, de.MsgID, de.Args...)
		iss.Code = de.Code
		rep.Issues = append(rep.Issues, iss)
	}
	rep.CatalogApplied = changed
	return m.app.Snapshot(ctx)
}

// sourcesPlan — прочитанная корневая секция sources: валидированные
// определения (применяются до записей, upsert по коду) и их коды
// (разрешение ссылок записей в dry-run). Гейт — проблемы читателя
// (форма) и валидации отключают применение целиком: ссылки записей
// на новые коды получат собственные проблемы unknown_source.
type sourcesPlan struct {
	defs  []service.SourceInput
	codes map[string]bool
	apply bool
}

// planSources читает корневую секцию sources и валидирует определения
// по итоговому снимку. При контрольном прогоне снимок гипотетический.
func (m *Importer) planSources(ctx context.Context, tree value, read *catalog.Snapshot, rep *Report) sourcesPlan {
	if tree.kind == kindNull {
		return sourcesPlan{}
	}
	defs, issues := ReadSourcesSection(tree)
	rep.Issues = append(rep.Issues, issues...)
	// Проблемы читателя не маскируют проблемы значений: валидация
	// сервиса идёт по прочитанным определениям и накопляется вместе с
	// проблемами формы (как метасхема у секции catalog — полный список
	// за один прогон).
	apply := len(issues) == 0
	if err := m.app.Services().Sources.Preview(ctx, defs, read); err != nil {
		iss := issuef(0, domain.MsgInternalError, err.Error())
		if de, ok := domain.AsError(err); ok {
			iss = issuef(0, de.MsgID, de.Args...)
			iss.Code = de.Code
		}
		rep.Issues = append(rep.Issues, iss)
		apply = false
	}
	if !apply {
		return sourcesPlan{defs: defs}
	}
	codes := make(map[string]bool, len(defs))
	for _, d := range defs {
		codes[d.Code] = true
	}
	return sourcesPlan{defs: defs, codes: codes, apply: true}
}

// commitSources применяет план источников до записей (ссылки записей
// разрешаются по реестру): в dry-run — без записи; иначе — upsert
// по коду, отчёт отмечает фактическое изменение реестра (повторный
// импорт того же файла ревизию не двигает — идемпотентность).
func (m *Importer) commitSources(ctx context.Context, plan sourcesPlan, read *catalog.Snapshot,
	dryRun bool, rep *Report) error {
	if !plan.apply || dryRun {
		return nil
	}
	changed, err := m.app.Services().Sources.Apply(ctx, plan.defs, read)
	if err != nil {
		if de, ok := domain.AsError(err); ok && (de.Code == domain.CodeValidationFailed || de.Code == domain.CodeUnknownSource) {
			iss := issuef(0, de.MsgID, de.Args...)
			iss.Code = de.Code
			rep.Issues = append(rep.Issues, iss)
			return nil
		}
		return err
	}
	rep.SourcesApplied = changed
	return nil
}

type recordKey struct {
	kind domain.Kind
	name string
}

type pendingRecord struct {
	rec     Record
	key     recordKey
	lastErr error
}

// applyRecords применяет записи: многопроходное разрешение исходящих
// ссылок-аналогов (прямые ссылки на позднейшие записи файла), исходы
// считаются по записям. Dry-run зеркалит реальный прогон тем же
// многопроходным алгоритмом (применение записи — DryRun по снимку,
// применённая часть — симуляция в памяти): записи, которые реальный
// прогон отвергнет, не считаются существующими целями ссылок последующих
// проходов — прогноз контрольного прогона сходится с применением.
// Ссылки на создаваемые этим же прогоном обозначения допускаются.
// sourceCodes — коды источников корневой секции этого же файла
// (разрешение ссылок dry-run; реальный импорт применяет реестр до
// записей). Итоговый исход каждой записи отмечается прогрессом
// (o.appliedOutcome).
func (m *Importer) applyRecords(ctx context.Context, records []Record, snap *catalog.Snapshot,
	dryRun bool, rep *Report, o *importOptions, sourceCodes map[string]bool) {
	if len(records) == 0 {
		return
	}
	var preview *service.PendingDesignations
	if dryRun {
		pending := service.NewImportPreview(sourceCodes)
		preview = &pending
	}
	// upsert — применение записи текущего режима: реальный прогон пишет,
	// dry-run проверяет по снимку с симуляцией применённой части.
	upsert := func(in service.DeviceInput) (service.Outcome, error) {
		if dryRun {
			return m.app.Services().Devices.DryRun(ctx, in, snap, *preview)
		}
		return m.app.Services().Devices.Upsert(ctx, in)
	}
	queue := make([]*pendingRecord, 0, len(records))
	for i := range records {
		rec := records[i]
		in := rec.Input
		p, err := domain.ParseDesignationForSystem(in.Name, in.System, in.Kind)
		key := recordKey{rec.Kind, p.Designation}
		if err != nil {
			key.name = in.Name
		}
		queue = append(queue, &pendingRecord{rec: rec, key: key})
	}
	recordOutcome := func(outcome service.Outcome) {
		switch outcome {
		case service.OutcomeAdded:
			rep.Added++
		case service.OutcomeUpdatedExisting:
			rep.Updated++
		case service.OutcomeSkipped:
			rep.Skipped++
		}
		o.appliedOutcome()
	}
	recordIssue := func(p *pendingRecord, err error) {
		rep.Rejected++
		rep.Issues = append(rep.Issues, issueFromError(p.rec, err))
		o.appliedOutcome()
	}

	// Пока первая правка ждёт аналог, следующие правки той же
	// карточки не могут её обогнать.
	for len(queue) > 0 {
		blocked := make(map[recordKey]bool)
		var next []*pendingRecord
		for _, p := range queue {
			if blocked[p.key] {
				next = append(next, p)
				continue
			}
			outcome, err := upsert(p.rec.Input)
			switch {
			case isAnalogNotFound(err):
				p.lastErr = err
				blocked[p.key] = true
				next = append(next, p)
			case err != nil:
				recordIssue(p, err)
			default:
				recordOutcome(outcome)
			}
		}
		if len(next) == len(queue) {
			done := m.resolveWaiting(ctx, next, snap, preview, recordIssue, recordOutcome)
			queue = queue[:0]
			for _, p := range next {
				if !done[p] {
					queue = append(queue, p)
				}
			}
		} else {
			queue = next
		}
	}
}

// resolveWaiting разбирает очередь без прогресса. Отсутствующие цели
// дают ошибку их владельцам. Взаимные ссылки новых записей одного
// класса разрешаются внутри одной транзакции.
func (m *Importer) resolveWaiting(ctx context.Context, queue []*pendingRecord, snap *catalog.Snapshot, preview *service.PendingDesignations,
	reject func(*pendingRecord, error), success func(service.Outcome)) map[*pendingRecord]bool {
	first := make(map[recordKey]*pendingRecord)
	for _, p := range queue {
		if first[p.key] == nil {
			first[p.key] = p
		}
	}
	done := make(map[*pendingRecord]bool)
	for _, p := range queue {
		if first[p.key] != p {
			continue
		}
		if len(p.targets(first)) == 0 {
			reject(p, p.lastErr)
			done[p] = true
		}
	}
	if len(done) > 0 {
		return done
	}

	// Для записи, ссылающейся на цикл, достаточно дождаться его
	// фиксации. Включать её в группу нельзя, иначе ошибочная строка
	// может занять обозначение или синоним корректной карточки.
	candidates := make(map[recordKey]*pendingRecord)
	var start *pendingRecord
	for _, p := range queue {
		if p.key.kind != queue[0].key.kind || first[p.key] != p {
			continue
		}
		if preview != nil && preview.Created(p.key.kind, p.key.name) {
			continue
		}
		_, found, err := m.app.Services().Devices.Get(ctx, p.key.kind, p.key.name)
		if err != nil {
			reject(p, err)
			done[p] = true
			return done
		}
		if !found {
			candidates[p.key] = p
			if start == nil {
				start = p
			}
		}
	}
	if start == nil {
		// Другой писатель мог создать цели после начала прохода.
		reject(queue[0], queue[0].lastErr)
		done[queue[0]] = true
		return done
	}
	group := analogGroup(start, candidates)
	var batch []*pendingRecord
	var inputs []service.DeviceInput
	for _, p := range queue {
		if group[p] {
			batch = append(batch, p)
			inputs = append(inputs, p.rec.Input)
		}
	}
	if i, err := m.app.CreateAnalogCycle(ctx, inputs, snap, preview); err != nil {
		reject(batch[i], err)
		done[batch[i]] = true
		return done
	}
	for _, p := range batch {
		success(service.OutcomeAdded)
		done[p] = true
	}
	return done
}

func (p *pendingRecord) targets(first map[recordKey]*pendingRecord) []*pendingRecord {
	in := p.rec.Input
	links := in.AnalogsAdd
	if in.Analogs != nil {
		links = *in.Analogs
	}
	var out []*pendingRecord
	for _, a := range links {
		name, err := domain.Canonicalize(a.Designation)
		if target := first[recordKey{p.key.kind, name}]; err == nil && target != nil {
			out = append(out, target)
		}
	}
	return out
}

// analogGroup выбирает первую компоненту сильной связности без исходящих
// рёбер к другим новым записям (алгоритм Тарьяна). При первом замыкании
// компоненты обход заканчивается, все посещённые вершины ещё в стеке.
// Одиночная вершина без цикла означает ссылку на отсутствующую цель.
func analogGroup(start *pendingRecord, candidates map[recordKey]*pendingRecord) map[*pendingRecord]bool {
	var stack []*pendingRecord
	order := make(map[*pendingRecord]int)
	group := make(map[*pendingRecord]bool)
	var visit func(*pendingRecord) int
	visit = func(p *pendingRecord) int {
		pos := len(stack)
		order[p] = pos
		stack = append(stack, p)
		low := pos
		for _, target := range p.targets(candidates) {
			n, seen := order[target]
			if !seen {
				n = visit(target)
				if len(group) > 0 {
					return low
				}
			}
			low = min(low, n)
		}
		if low == pos {
			for _, member := range stack[pos:] {
				group[member] = true
			}
		}
		return low
	}
	visit(start)
	return group
}

// isAnalogNotFound — ошибка разрешения аналога (цель не найдена):
// выделенный код unknown_analog — ошибка значения тела, а не отсутствия
// ресурса (у Upsert кодов not_found нет).
func isAnalogNotFound(err error) bool {
	de, ok := domain.AsError(err)
	return ok && de.Code == domain.CodeUnknownAnalog
}

// issueFromError — проблема записи из ошибки домена.
func issueFromError(rec Record, err error) Issue {
	iss := issuef(rec.Line, domain.MsgInternalError, err.Error())
	if de, ok := domain.AsError(err); ok {
		iss.Code = de.Code
		iss.MsgID = de.MsgID
		iss.Args = de.Args
		iss.Message = de.Message
	}
	iss.Record = rec.Input.Name
	return iss
}
