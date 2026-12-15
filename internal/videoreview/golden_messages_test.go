package videoreview

// Каждый ключ задаёт первое нарушенное правило. Позиции, времена и длины
// взяты из входов эталона независимо от обхода полей в ParseReport.
var reportMessages = map[string]string{
	"unknown-frame":           textReportUnknownFrame(1),
	"time-between-frames":     textReportTimeWitness(1, 0.25),
	"time-at-duration":        textReportTimeRange(1, 1, 1),
	"time-beyond-millisecond": textReportTimeWitness(1, 0.5011),
	"negative-time":           textReportTimeRange(1, -0.1, 1),
	"empty-frame-ids":         textReportFrameCount(1, 0),
	"duplicate-frame-ids":     textReportDuplicateFrame(1),
	"nine-frame-ids":          textReportFrameCount(1, 9),
	"extra-finding-key":       textReportFindingShape(1),
	"extra-report-key":        textReportExtraKeys(),
	"missing-limitations":     textReportLimitationsList(),
	"empty-limitations":       textReportLimitationsCount(0),
	"blank-limitation":        textReportEmptyText(textReportLimitationPlace(1), 1000),
	"long-limitation":         textReportLongText(textReportLimitationPlace(1), 1001, 1000),
	"twenty-one-limitations":  textReportLimitationsCount(21),
	"empty-findings":          textReportFindingsCount(0),
	"forty-one-findings":      textReportFindingsCount(41),
	"schema-2":                textReportSchemaVersion(),
	"blank-summary":           textReportEmptyText("summary", 4000),
	"summary-4001":            textReportLongText("summary", 4001, 4000),
	"emoji-summary-over":      textReportLongText("summary", 4002, 4000),
	"bad-verdict":             textReportVerdict(1),
	"string-time":             textReportTimeNumber(1),
	"description-2001":        textReportLongText(textReportDescriptionPlace(1), 2001, 2000),
	"not-json":                textReportNotObject(),
	"zero-duration":           textReportTimeRange(1, 0.5, 0),
}

// Причины недоступности действий и отказ чтения повреждённого файла.
// Записанные в latest.json ошибки сверяются дословно и в файле, и в представлении.
var reviewMessages = map[string]string{
	"busy":               textBusy,
	"videoRequired":      textVideoRequired,
	"toolsMissing":       textToolsMissing,
	"referencesRequired": textReferencesRequired,
	"stageType":          stageTypeMessage,
	"sourceChanged":      textSourceChanged,
	"invalidPackage":     textInvalidPackage,
	"invalidReport":      textInvalidReport,
	"outsideProject":     textPathOutsideProject("${path}"),
}
