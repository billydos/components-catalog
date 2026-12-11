package cli

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
	"github.com/billydos/components-catalog/internal/i18n"
	"github.com/billydos/components-catalog/internal/importer"
	"github.com/billydos/components-catalog/internal/service"
	"github.com/billydos/components-catalog/internal/storage"
)

// Команды CLI — тонкие транспорты над сервисным слоем (справка из
// каталога — catalog list). Вывод детерминирован для закрепления
// тестами.

// Version — версия сборки catalogctl: значение внедряется релизной
// сборкой (-ldflags "-X …/internal/cli.Version=v1.2.3",
// .github/workflows/release.yml); локальная сборка — «(devel)».
var Version = "(devel)"

// runVersion — version: печать версии сборки.
func runVersion(_ context.Context, opts *options, _ []string, stdout, _ io.Writer) int {
	fmt.Fprintln(stdout, i18n.Message(opts.langOf(), string(domain.MsgCliVersion), Version))
	return 0
}

func runInit(ctx context.Context, opts *options, pos []string, stdout, stderr io.Writer) int {
	app, err := openApp(ctx, opts, true)
	if err != nil {
		return fail(stderr, opts.langOf(), err)
	}
	defer app.Close() //nolint:errcheck — закрытие при выходе
	_, dsn, err := opts.dsnOf()
	if err != nil {
		return fail(stderr, opts.langOf(), err)
	}
	// DSN отображается с маскированным паролем (sqlite-пути функция
	// пропускает без изменений).
	fmt.Fprintf(stdout, "%s\n", i18n.Message(opts.langOf(), string(domain.MsgCliDbInitialized),
		storage.MaskDSN(dsn), appDialect(opts)))
	return 0
}

func appDialect(opts *options) string {
	dialect, _, _ := opts.dsnOf()
	return dialect
}

// runMigrate — миграция схемы базы к версии модуля (план 09): применение
// шагов либо (с --dry-run) план без записи. Открытие — в режиме миграции
// (прежняя версия базы допустима), сида не наводятся: миграция — явное
// действие над схемой существующей базы. Страховка отката — внешний
// бэкап до миграции (рекомендация в описании команды).
func runMigrate(ctx context.Context, opts *options, pos []string, stdout, stderr io.Writer) int {
	cfg, err := appConfig(opts, false, true)
	if err != nil {
		return fail(stderr, opts.langOf(), err)
	}
	app, err := service.Open(ctx, cfg)
	if err != nil {
		return fail(stderr, opts.langOf(), err)
	}
	defer app.Close() //nolint:errcheck — закрытие при выходе
	lang := opts.langOf()
	if opts.dryRun {
		plan, err := app.MigrationPlan(ctx)
		if err != nil {
			return fail(stderr, lang, err)
		}
		fmt.Fprintf(stdout, "%s\n", i18n.Message(lang, string(domain.MsgCliMigratePlan), plan.Current))
		for _, s := range plan.Steps {
			fmt.Fprintf(stdout, "%s\n", i18n.Message(lang, string(domain.MsgCliMigrateStep), s.To, s.Desc))
		}
		return 0
	}
	rep, err := app.Migrate(ctx)
	if err != nil {
		return fail(stderr, lang, err)
	}
	if rep.From == rep.To {
		fmt.Fprintf(stdout, "%s\n", i18n.Message(lang, string(domain.MsgCliMigrateUptodate), rep.To))
		return 0
	}
	fmt.Fprintf(stdout, "%s\n", i18n.Message(lang, string(domain.MsgCliMigrateDone), rep.From, rep.To, rep.Steps))
	return 0
}

// runParse — разбор обозначений с автодетектом класса и системы;
// без --db/--dsn работает над реестрами домена (названия — снимок сида
// в памяти), с базой — над каталогом базы.
func runParse(ctx context.Context, opts *options, pos []string, stdout, stderr io.Writer) int {
	exit := 0
	if opts.hasDB() {
		app, err := openApp(ctx, opts, false)
		if err != nil {
			return fail(stderr, opts.langOf(), err)
		}
		defer app.Close() //nolint:errcheck
		snap, err := app.Snapshot(ctx)
		if err != nil {
			return fail(stderr, opts.langOf(), err)
		}
		nm := newNames(snap, opts.langOf())
		for _, arg := range pos {
			p, err := app.Services().Designations.ParseForSystem(ctx, arg, domain.System(opts.system), opts.kindFlagOf())
			if err != nil {
				PrintError(stderr, opts.langOf(), err)
				exit = 1
				continue
			}
			printParsed(stdout, nm, p)
		}
		return exit
	}
	snap, err := service.SeedSnapshot()
	if err != nil {
		return fail(stderr, opts.langOf(), err)
	}
	nm := newNames(snap, opts.langOf())
	for _, arg := range pos {
		p, err := domain.ParseDesignationForSystem(arg, domain.System(opts.system), opts.kindFlagOf())
		if err != nil {
			PrintError(stderr, opts.langOf(), err)
			exit = 1
			continue
		}
		printParsed(stdout, nm, p)
	}
	return exit
}

func runAdd(ctx context.Context, opts *options, pos []string, stdout, stderr io.Writer) int {
	app, err := openApp(ctx, opts, true)
	if err != nil {
		return fail(stderr, opts.langOf(), err)
	}
	defer app.Close() //nolint:errcheck
	exit := 0
	for _, arg := range pos {
		in := service.DeviceInput{Name: arg, System: domain.System(opts.system), Kind: opts.kindFlagOf()}
		outcome, err := app.Services().Devices.Upsert(ctx, in)
		if err != nil {
			PrintError(stderr, opts.langOf(), fmt.Errorf("%s: %w", arg, err))
			exit = 1
			continue
		}
		fmt.Fprintf(stdout, "%s: %s\n", arg, outcomeText(opts.langOf(), outcome))
	}
	return exit
}

func outcomeText(lang i18n.Language, o service.Outcome) string {
	switch o {
	case service.OutcomeAdded:
		return i18n.Message(lang, string(domain.MsgCliOutcomeAdded))
	case service.OutcomeUpdatedExisting:
		return i18n.Message(lang, string(domain.MsgCliOutcomeUpdated))
	default:
		return i18n.Message(lang, string(domain.MsgCliOutcomeSkipped))
	}
}

// runImport — импорт файла наполнения (формат — по расширению);
// «-» — стандартный ввод.
func runImport(ctx context.Context, opts *options, pos []string, stdout, stderr io.Writer) int {
	app, err := openApp(ctx, opts, true)
	if err != nil {
		return fail(stderr, opts.langOf(), err)
	}
	defer app.Close() //nolint:errcheck
	f, closeFile, err := openInput(pos[0])
	if err != nil {
		return fail(stderr, opts.langOf(), err)
	}
	defer closeFile() //nolint:errcheck
	rep, err := importer.New(app).Import(ctx, f, pos[0], opts.dryRun)
	if err != nil {
		return fail(stderr, opts.langOf(), fmt.Errorf("%s: %w", pos[0], err))
	}
	return printReport(stdout, stderr, opts.langOf(), &rep)
}

// Подкоманды catalog — самостоятельные команды реестра со своими
// флагами (строгость: флаг соседней подкоманды — ошибка); адаптеры
// приводят их к общей сигнатуре исполнителей реестра.

func runCatalogImportCmd(ctx context.Context, opts *options, pos []string, stdout, stderr io.Writer) int {
	return runCatalogImport(ctx, opts, pos[0], stdout, stderr)
}

func runCatalogListCmd(ctx context.Context, opts *options, pos []string, stdout, stderr io.Writer) int {
	return runCatalogList(ctx, opts, stdout, stderr)
}

// runCatalogExport — выгрузка каталога: без позиционных аргументов — в
// stdout, с аргументом — в файл назначения («-» — stdout, как у import).
// Формат — по --format (не по расширению файла); ошибки создания и записи
// файла — доменные ошибки cli_file_write.
func runCatalogExport(ctx context.Context, opts *options, pos []string, stdout, stderr io.Writer) int {
	app, err := openApp(ctx, opts, false)
	if err != nil {
		return fail(stderr, opts.langOf(), err)
	}
	defer app.Close() //nolint:errcheck
	format, err := exportFormat(opts)
	if err != nil {
		return fail(stderr, opts.langOf(), err)
	}
	var out io.Writer = stdout
	name := ""
	if len(pos) == 1 && pos[0] != "-" {
		name = pos[0]
		f, err := os.Create(name)
		if err != nil {
			return fail(stderr, opts.langOf(), domain.NewErrorf(domain.CodeValidationFailed,
				domain.MsgCliFileWrite, name, err))
		}
		out = f
		defer f.Close() //nolint:errcheck — закрытие при выходе
	}
	if err := importer.New(app).ExportCatalog(ctx, out, format); err != nil {
		if name == "" {
			return fail(stderr, opts.langOf(), err)
		}
		return fail(stderr, opts.langOf(), domain.NewErrorf(domain.CodeValidationFailed,
			domain.MsgCliFileWrite, name, err))
	}
	return 0
}

func runCatalogImport(ctx context.Context, opts *options, name string, stdout, stderr io.Writer) int {
	app, err := openApp(ctx, opts, true)
	if err != nil {
		return fail(stderr, opts.langOf(), err)
	}
	defer app.Close() //nolint:errcheck
	f, closeFile, err := openInput(name)
	if err != nil {
		return fail(stderr, opts.langOf(), err)
	}
	defer closeFile() //nolint:errcheck
	rep, err := importer.New(app).ImportCatalogFile(ctx, f, name, opts.dryRun)
	if err != nil {
		return fail(stderr, opts.langOf(), fmt.Errorf("%s: %w", name, err))
	}
	return printReport(stdout, stderr, opts.langOf(), &rep)
}

// runCatalogList — справка из каталога: классы, системы, группы/секции,
// параметры и атрибуты (для составления файлов наполнения).
func runCatalogList(ctx context.Context, opts *options, stdout, stderr io.Writer) int {
	app, err := openApp(ctx, opts, false)
	if err != nil {
		return fail(stderr, opts.langOf(), err)
	}
	defer app.Close() //nolint:errcheck
	snap, err := app.Snapshot(ctx)
	if err != nil {
		return fail(stderr, opts.langOf(), err)
	}
	lang := opts.langOf()
	nm := newNames(snap, lang)
	fmt.Fprintln(stdout, nm.msg(domain.MsgCliHKinds))
	for _, k := range snap.Kinds {
		fmt.Fprintf(stdout, "  %s — %s\n", k.Code, nm.KindName(string(k.Code)))
	}
	fmt.Fprintln(stdout, nm.msg(domain.MsgCliHSystems))
	for _, s := range snap.Systems {
		fmt.Fprintf(stdout, "  %s — %s\n", s.Code, nm.SystemName(string(s.Code)))
	}
	fmt.Fprintln(stdout, nm.msg(domain.MsgCliHGroups))
	for _, g := range snap.Groups {
		fmt.Fprintln(stdout, nm.msg(domain.MsgCliGroupLine, g.SectionName, nm.GroupName(g.Code), g.Code))
	}
	fmt.Fprintln(stdout, nm.msg(domain.MsgCliHParams))
	// Порядок справки — канонический порядок каталога (единая реализация
	// с карточкой — catalog.CompareParameterDefs); снимок из БД упорядочен
	// по коду — сортируется копия.
	params := append([]catalog.ParameterDef(nil), snap.Parameters...)
	slices.SortFunc(params, catalog.CompareParameterDefs)
	for _, p := range params {
		unit := cmp.Or(p.Unit, "—")
		fmt.Fprintln(stdout, nm.msg(domain.MsgCliParamLine,
			p.Code, nm.ParameterName(p.Code), sectionOf(snap, p.Group), string(p.ValueType), unit,
			nm.PriorityName(string(p.Priority.OrDefault()))))
	}
	fmt.Fprintln(stdout, nm.msg(domain.MsgCliHAttrs))
	for _, a := range snap.Attributes {
		fmt.Fprintln(stdout, nm.msg(domain.MsgCliAttrListLine,
			a.Code, nm.AttributeName(a.Code), string(a.Type)))
	}
	return 0
}

func sectionOf(snap *catalog.Snapshot, group string) string {
	if g, ok := snap.Group(group); ok {
		return g.SectionName
	}
	return group
}

// canonicalizeFilter канонизирует значение словарного фильтра поиска
// (material, subclass, adjustment, category): код либо отображаемое
// название локали → стабильный код. Словарь category — каталожные коды
// снимка базы команды (snap nil — фильтр category недопустим). Значение
// base (тип записи) канонизируется как обозначение.
func canonicalizeFilter(name, value string, snap *catalog.Snapshot) (string, error) {
	switch name {
	case "material":
		if code, ok := newNames(snap, i18n.En).codeByName(catalog.NameMaterials, value,
			catalog.DictionaryCodes(catalog.NameMaterials)); ok {
			return code, nil
		}
		return value, domain.NewErrorf(domain.CodeValidationFailed,
			domain.MsgUnknownMaterial, value)
	case "subclass":
		if code, ok := newNames(snap, i18n.En).codeByName(catalog.NameSubclasses, value,
			catalog.DictionaryCodes(catalog.NameSubclasses)); ok {
			return code, nil
		}
		return value, domain.NewErrorf(domain.CodeValidationFailed,
			domain.MsgUnknownSubclass, value, strings.Join(domain.SubclassCodes(), ", "))
	case "adjustment":
		if code, ok := newNames(snap, i18n.En).codeByName(catalog.NameAdjustments, value,
			catalog.DictionaryCodes(catalog.NameAdjustments)); ok {
			return code, nil
		}
		return value, domain.NewErrorf(domain.CodeValidationFailed,
			domain.MsgUnknownAdjust, value, strings.Join(domain.AdjustmentCodes(), ", "))
	case "base":
		canonical, err := domain.Canonicalize(value)
		if err != nil {
			return value, err
		}
		return canonical, nil
	case "category":
		if snap != nil {
			// Категория канонизируется и названием любого из хранимых языков.
			if code, ok := newNames(snap, i18n.En).codeByName(catalog.NameCategories, value, snap.CategoryCodes()); ok {
				return code, nil
			}
			return value, domain.NewErrorf(domain.CodeValidationFailed,
				domain.MsgUnknownCategory, value, strings.Join(snap.CategoryCodes(), ", "))
		}
	}
	return value, nil
}

// runList — список записей с фильтрами; необязательный позиционный
// аргумент «all» — вывод всех записей без пагинации: CLI итерирует
// страницы поиска по потолку limit (контракт сервиса ≤ 200 не меняется),
// с --limit/--offset аргумент несовместим.
func runList(ctx context.Context, opts *options, pos []string, stdout, stderr io.Writer) int {
	all := len(pos) == 1
	if all {
		if pos[0] != "all" {
			return fail(stderr, opts.langOf(), domain.NewErrorf(domain.CodeValidationFailed,
				domain.MsgCliListArg, pos[0]))
		}
		if opts.seen["limit"] || opts.seen["offset"] {
			return fail(stderr, opts.langOf(), domain.NewErrorf(domain.CodeValidationFailed,
				domain.MsgCliListAllFlags))
		}
	}
	app, err := openApp(ctx, opts, false)
	if err != nil {
		return fail(stderr, opts.langOf(), err)
	}
	defer app.Close() //nolint:errcheck
	snap, err := app.Snapshot(ctx)
	if err != nil {
		return fail(stderr, opts.langOf(), err)
	}

	query := service.SearchQuery{
		Kind:   opts.kindFlagOf(),
		System: domain.System(opts.system),
		Query:  opts.q,
	}
	if all {
		query.Limit = service.SearchLimitMax
	} else {
		query.Limit, query.Offset = opts.limit, opts.offset
	}
	for _, name := range []string{"material", "subclass", "adjustment", "category", "series", "letters", "construction", "base"} {
		if v, ok := opts.texts[name]; ok {
			// Словарные фильтры: вход канонизируется к коду словаря
			// (код либо отображаемое название локали — D9; category —
			// коды каталожного словаря этой базы), base — как обозначение.
			code, err := canonicalizeFilter(name, v, snap)
			if err != nil {
				return fail(stderr, opts.langOf(), err)
			}
			query.Fields = append(query.Fields, service.FieldFilter{Field: name, Text: code})
		}
	}
	for _, name := range []string{"junctions", "group", "number"} {
		if v, ok := opts.nums[name]; ok {
			field := name
			if field == "number" {
				field = "dev_number"
			}
			query.Fields = append(query.Fields, service.FieldFilter{Field: field, Num: v, HasNum: true, Op: service.OpEq})
		}
	}
	tw := tabwriter.NewWriter(stdout, 2, 8, 2, ' ', 0)
	for {
		page, err := app.Services().Devices.Search(ctx, query)
		if err != nil {
			return fail(stderr, opts.langOf(), err)
		}
		for _, item := range page.Items {
			fmt.Fprintf(tw, "%s\t%s\t%s\n", item.Designation, string(item.Kind), string(item.System))
		}
		// «all»: короткая страница — выборка исчерпана; иначе — следующая
		// страница поиска (сортировка детерминирована финальным
		// (kind, designation)).
		if !all || len(page.Items) < query.Limit {
			break
		}
		query.Offset += len(page.Items)
	}
	if err := tw.Flush(); err != nil {
		return fail(stderr, opts.langOf(), err)
	}
	return 0
}

func runInfo(ctx context.Context, opts *options, pos []string, stdout, stderr io.Writer) int {
	app, err := openApp(ctx, opts, false)
	if err != nil {
		return fail(stderr, opts.langOf(), err)
	}
	defer app.Close() //nolint:errcheck
	card, found, err := app.Services().Devices.Get(ctx, opts.kindFlagOf(), pos[0])
	if err != nil {
		return fail(stderr, opts.langOf(), fmt.Errorf("%s: %w", pos[0], err))
	}
	if !found {
		return fail(stderr, opts.langOf(), notFound(pos[0]))
	}
	snap, err := app.Snapshot(ctx)
	if err != nil {
		return fail(stderr, opts.langOf(), err)
	}
	printCard(stdout, opts.langOf(), card, snap)
	return 0
}

func notFound(designation string) error {
	return domain.NewErrorf(domain.CodeNotFound, domain.MsgCliRecordNotFound, designation)
}

func runFind(ctx context.Context, opts *options, pos []string, stdout, stderr io.Writer) int {
	app, err := openApp(ctx, opts, false)
	if err != nil {
		return fail(stderr, opts.langOf(), err)
	}
	defer app.Close() //nolint:errcheck
	res, err := app.Services().Devices.Find(ctx, opts.kindFlagOf(), pos[0])
	if err != nil {
		return fail(stderr, opts.langOf(), fmt.Errorf("%s: %w", pos[0], err))
	}
	if res.Found != nil {
		snap, err := app.Snapshot(ctx)
		if err != nil {
			return fail(stderr, opts.langOf(), err)
		}
		if res.MatchedBySynonym != "" {
			fmt.Fprintf(stdout, "%s\n", i18n.Message(opts.langOf(), string(domain.MsgCliFindSynonym),
				pos[0], res.Found.Designation))
		}
		printCard(stdout, opts.langOf(), res.Found, snap)
		return 0
	}
	if res.Suggestion != nil {
		snap, err := app.Snapshot(ctx)
		if err != nil {
			return fail(stderr, opts.langOf(), err)
		}
		fmt.Fprintf(stdout, "%s\n", i18n.Message(opts.langOf(), string(domain.MsgCliFindSuggestion),
			pos[0], res.Suggestion.Designation))
		printCard(stdout, opts.langOf(), res.Suggestion, snap)
		return 1
	}
	if res.TypeSuggestion != nil {
		snap, err := app.Snapshot(ctx)
		if err != nil {
			return fail(stderr, opts.langOf(), err)
		}
		fmt.Fprintf(stdout, "%s\n", i18n.Message(opts.langOf(), string(domain.MsgCliFindType),
			pos[0], res.TypeSuggestion.Designation))
		printCard(stdout, opts.langOf(), res.TypeSuggestion, snap)
		return 1
	}
	fmt.Fprintf(stdout, "%s\n", i18n.Message(opts.langOf(), string(domain.MsgCliFindNotFound), pos[0]))
	return 1
}

func runDelete(ctx context.Context, opts *options, pos []string, stdout, stderr io.Writer) int {
	app, err := openApp(ctx, opts, false)
	if err != nil {
		return fail(stderr, opts.langOf(), err)
	}
	defer app.Close() //nolint:errcheck
	exit := 0
	for _, arg := range pos {
		if opts.dryRun {
			// Контрольный прогон: проверяется существование записи,
			// удаления не происходит.
			_, found, err := app.Services().Devices.Get(ctx, opts.kindFlagOf(), arg)
			if err != nil {
				PrintError(stderr, opts.langOf(), fmt.Errorf("%s: %w", arg, err))
				exit = 1
				continue
			}
			if !found {
				PrintError(stderr, opts.langOf(), notFound(arg))
				exit = 1
				continue
			}
			fmt.Fprintf(stdout, "%s\n", i18n.Message(opts.langOf(), string(domain.MsgCliDeleteDryRun), arg))
			continue
		}
		deleted, err := app.Services().Devices.Delete(ctx, opts.kindFlagOf(), arg)
		if err != nil {
			PrintError(stderr, opts.langOf(), fmt.Errorf("%s: %w", arg, err))
			exit = 1
			continue
		}
		if !deleted {
			PrintError(stderr, opts.langOf(), notFound(arg))
			exit = 1
			continue
		}
		fmt.Fprintf(stdout, "%s\n", i18n.Message(opts.langOf(), string(domain.MsgCliDeleted), arg))
	}
	return exit
}

func runCount(ctx context.Context, opts *options, pos []string, stdout, stderr io.Writer) int {
	app, err := openApp(ctx, opts, false)
	if err != nil {
		return fail(stderr, opts.langOf(), err)
	}
	defer app.Close() //nolint:errcheck
	var kind *domain.Kind
	if opts.kind != "" {
		k := opts.kindFlagOf()
		snap, err := app.Snapshot(ctx)
		if err != nil {
			return fail(stderr, opts.langOf(), err)
		}
		if _, ok := snap.Kind(k); !ok {
			return fail(stderr, opts.langOf(), domain.NewErrorf(domain.CodeValidationFailed,
				domain.MsgKindUnknown, string(k)))
		}
		kind = &k
	}
	n, err := app.Services().Devices.Count(ctx, kind)
	if err != nil {
		return fail(stderr, opts.langOf(), err)
	}
	fmt.Fprintln(stdout, strconv.Itoa(n))
	return 0
}

func runExport(ctx context.Context, opts *options, pos []string, stdout, stderr io.Writer) int {
	app, err := openApp(ctx, opts, false)
	if err != nil {
		return fail(stderr, opts.langOf(), err)
	}
	defer app.Close() //nolint:errcheck
	format, err := exportFormat(opts)
	if err != nil {
		return fail(stderr, opts.langOf(), err)
	}
	var kind *domain.Kind
	if opts.kind != "" {
		k := opts.kindFlagOf()
		kind = &k
	}
	if err := importer.New(app).Export(ctx, stdout, format, kind); err != nil {
		return fail(stderr, opts.langOf(), err)
	}
	return 0
}

// exportFormat — формат экспорта (--format, по умолчанию jsonc).
func exportFormat(opts *options) (importer.Format, error) {
	if opts.format == "" {
		return importer.FormatJSONC, nil
	}
	return importer.ParseFormat(opts.format)
}

// printReport печатает итог импорта и проблемы; код 1 при проблемах.
// Итог и проблемы локализуются каталогом сообщений (import_summary*,
// import_issue*), позиция проблемы — из структурных полей Issue.
func printReport(stdout, stderr io.Writer, lang i18n.Language, rep *importer.Report) int {
	head := ""
	if rep.DryRun {
		head = i18n.Message(lang, string(domain.MsgCliDryRunHead))
	}
	summary := i18n.Message(lang, string(domain.MsgImportSummary), rep.Records, rep.Added, rep.Updated, rep.Skipped)
	if rep.Rejected > 0 {
		summary += i18n.Message(lang, string(domain.MsgImportSummaryRejected), rep.Rejected)
	}
	if rep.CatalogApplied {
		summary += i18n.Message(lang, string(domain.MsgImportSummaryCatalog))
	}
	if rep.SourcesApplied {
		summary += i18n.Message(lang, string(domain.MsgImportSummarySources))
	}
	fmt.Fprintf(stdout, "%s%s: %s\n", head, rep.Name, summary)
	for _, issue := range rep.Issues {
		fmt.Fprintf(stderr, "%s\n", i18n.Message(lang, string(domain.MsgCliIssueLine), issueString(lang, issue)))
	}
	if rep.HasIssues() {
		return 1
	}
	return 0
}

// issueString — строка проблемы по локали: позиция (запись/строка/номер)
// и локализованное сообщение.
func issueString(lang i18n.Language, iss importer.Issue) string {
	msg := i18n.Message(lang, string(iss.MsgID), iss.Args...)
	switch {
	case iss.Record != "" && iss.Line > 0:
		return i18n.Message(lang, string(domain.MsgImportIssueRecordLine), iss.Record, iss.Line, msg)
	case iss.Record != "":
		return i18n.Message(lang, string(domain.MsgImportIssueRecord), iss.Record, msg)
	case iss.Line > 0:
		return i18n.Message(lang, string(domain.MsgImportIssueLine), iss.Line, msg)
	case iss.No > 0:
		return i18n.Message(lang, string(domain.MsgImportIssueNo), iss.No, msg)
	}
	return msg
}

// openInput открывает файл импорта («-» — стандартный ввод); вторым
// значением — функция закрытия (no-op для stdin).
func openInput(name string) (io.Reader, func(), error) {
	if name == "-" {
		return os.Stdin, func() {}, nil
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, nil, domain.NewErrorf(domain.CodeInvalidImportFile,
			domain.MsgCliFileOpen, name, err)
	}
	return f, func() { f.Close() }, nil //nolint:errcheck — закрытие при выходе
}
