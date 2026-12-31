package repodocs

// Area — область кода с документами-владельцами. Карта кода docs/code-map.md строится из этой
// таблицы: агент находит по ней нужный участок, а после изменения — документы, которые обязан
// обновить в том же коммите.
//
// Инварианты проверяет TestCodeMap: каждый Go-пакет репозитория и каждая страница
// frontend/src/renderer/pages перечислены ровно в одной области, каждый файл сервисов internal/app
// и каждый общий модуль frontend/src/shared назван в Paths хотя бы одной области, а все пути и
// документы существуют. Новый пакет, страница, файл сервиса или общий модуль без строки здесь
// роняет тест — так карта не отстаёт от кода.
type Area struct {
	// Title — название области в карте.
	Title string
	// Docs — документы-владельцы: правила и процессы области. Пусто, если отдельного документа
	// нет и устройство описано только комментариями пакетов.
	Docs []string
	// Packages — каталоги Go-пакетов от корня репозитория («.» — пакет main).
	Packages []string
	// Pages — имена страниц из frontend/src/renderer/pages.
	Pages []string
	// Paths — прочие каталоги и файлы области: файлы сервисов internal/app, общие модули,
	// компоненты и хуки интерфейса, части чужих страниц, скрипты, ресурсы. Пакет internal/app и
	// каталоги общих компонентов и хуков принадлежат своим областям целиком, а отдельный файл из
	// них называется там, чьё поведение он реализует, поэтому один путь может стоять в двух областях.
	Paths []string
}

// Areas — области в порядке карты. Порядок пакетов внутри области — порядок чтения: сначала
// владельцы данных, затем процессы и вспомогательные пакеты.
var Areas = []Area{
	{
		Title: "Точка входа и граница Wails",
		Docs: []string{
			"docs/development.md#точка-входа", "docs/development.md#wails-сервисы",
			"docs/development.md#нативные-проверки-окна",
		},
		Packages: []string{".", "internal/app", "internal/wire"},
		Paths: []string{
			"internal/app/app.go", "internal/app/native.go", "internal/app/native_check.go", "internal/app/smoke.go",
			"internal/app/detached_window.go", "internal/app/detached_window_linux.go",
			"internal/app/detached_window_other.go", "internal/app/detached_window_place.go",
			"internal/app/edit_keys_linux.go", "internal/app/edit_keys_other.go",
			"internal/app/icon_linux.go", "internal/app/icon_other.go",
			"scripts/make-media-fixtures.sh",
		},
	},
	{
		Title: "Контракт window.api и каркас интерфейса",
		Docs: []string{
			"docs/development.md#контракт-windowapi", "docs/development.md#интерфейс",
			"docs/ui/README.md", "docs/ui/structure.md", "docs/ui/layout.md", "docs/ui/theme.md",
			"docs/ui/texts.md", "docs/ui/storybook.md", "dev-skills/songframe-ui/SKILL.md",
			"testdata/contracts/README.md",
		},
		Pages: []string{"HelpPage", "NativeCheckPage", "NativePreviewPage"},
		Paths: []string{
			"frontend/src/shared/api.ts", "frontend/src/shared/types.ts",
			"frontend/src/shared/detached-window.ts", "frontend/src/shared/notifications.ts",
			"frontend/src/shared/texts", "frontend/src/shared/testing", "frontend/src/platform",
			"frontend/src/renderer/main.tsx", "frontend/src/renderer/App.tsx", "frontend/src/renderer/state.tsx",
			"frontend/src/renderer/navigation.ts", "frontend/src/renderer/theme.tsx",
			"frontend/src/renderer/theme-palette.ts", "frontend/src/renderer/format.ts",
			"frontend/src/renderer/network.ts", "frontend/src/renderer/file-filters.ts",
			"frontend/src/renderer/components", "frontend/src/renderer/hooks",
			"frontend/src/renderer/testing", "frontend/.storybook", "frontend/tests",
			"scripts/bindings.sh", "testdata/contracts",
		},
	},
	{
		Title: "Инфраструктура приложения",
		Docs: []string{
			"docs/development.md#процессы-задания-и-запись-файлов", "docs/development.md#каталог-состояния",
			"docs/development.md#компоненты", "internal/components/README.md",
			"internal/components/fixtures/README.md", "internal/jobs/testdata/README.md",
			"packaging/README.md#обновление-из-приложения",
		},
		Packages: []string{
			"internal/store", "internal/diagnostics", "internal/process", "internal/jobs",
			"internal/projectfs", "internal/filedigest", "internal/media", "internal/desktop",
			"internal/trash", "internal/components", "internal/mediacmd", "internal/appversion",
			"internal/updates", "internal/plural", "internal/drafts",
		},
		Pages: []string{"JobsPage", "ToolsPage"},
		Paths: []string{
			"internal/app/shell.go", "internal/app/jobs.go", "internal/app/components.go",
			"internal/app/component_connect.go", "internal/app/component_picker.go", "internal/app/updates.go",
			"frontend/src/shared/components.ts", "frontend/src/shared/updates.ts",
			"frontend/src/shared/drafts.ts", "frontend/src/shared/plural.ts",
			"frontend/src/renderer/diagnostics.ts", "frontend/src/renderer/hooks/useDraftBackup.ts",
			"frontend/src/renderer/components/DraftRestoreAlert.tsx", "frontend/src/renderer/assets/components",
		},
	},
	{
		Title: "Проект и исходники",
		Docs: []string{
			"dev-skills/songframe-project-contract/SKILL.md", "resources/templates/project/README.md",
			"resources/templates/project/plan/README.md", "resources/templates/project/source/README.md",
			"docs/scenario-workflow.md#сохранение-и-пересчёт-границ", "docs/development.md#редактор-листов-frameduet",
		},
		Packages: []string{
			"internal/project", "internal/projectfile", "internal/newproject", "internal/projectgit", "internal/status",
			"internal/sources", "internal/sourceedit", "internal/sourceinputs",
			"internal/referenceimage", "internal/cast", "internal/castregistry", "internal/covergen",
		},
		Pages: []string{"ProjectsPage", "NewProjectPage", "ProjectPage", "SourcesPage", "CastPage"},
		Paths: []string{
			"internal/app/project.go", "internal/app/project_edit.go", "internal/app/project_history.go",
			"internal/app/sheets.go", "frontend/src/shared/sheets.ts", "frontend/src/renderer/pages/ProductionPage/sheetPanels.ts", "frontend/src/renderer/components/SheetWorkspace.tsx",
			"internal/app/sources.go", "internal/app/scenario.go", "internal/app/cover.go",
			"internal/app/reference_images.go",
			"frontend/src/shared/video.ts", "frontend/src/shared/cover-generation.ts",
			"frontend/src/shared/reference-image-generation.ts",
			"frontend/src/renderer/components/ImageGenerateButton.tsx",
			"frontend/src/renderer/components/ImageGenerateDialog.tsx",
			"frontend/src/renderer/components/ReferenceImageComposer.tsx",
			"frontend/src/renderer/components/castRoutes.ts",
			"frontend/src/renderer/hooks/useImageGeneration.ts",
			"frontend/src/renderer/hooks/useReferenceImageComposer.ts",
			"frontend/src/renderer/hooks/useReferenceImageSupports.ts",
			"frontend/src/renderer/hooks/referenceImageOptions.ts",
			"resources/templates/project",
		},
	},
	{
		Title:    "Схемы локаций",
		Docs:     []string{"docs/schemes.md"},
		Packages: []string{"internal/schemes", "internal/viewframe"},
		Pages:    []string{"SchemesPage", "CameraViewPage"},
		Paths: []string{
			"internal/app/schemes.go", "internal/app/camera_window.go",
			"frontend/src/shared/schemes.ts", "frontend/src/shared/scheme-presets.ts",
			"frontend/src/shared/scheme-editing.ts", "frontend/src/shared/scheme-canvas.ts",
			"frontend/src/shared/scheme-volume.ts", "frontend/src/shared/camera3d.ts",
			"frontend/src/shared/viewpoint.ts", "frontend/src/shared/viewpoint-camera.ts",
			"frontend/src/shared/camera-window.ts", "frontend/src/shared/viewframe.ts",
			"frontend/src/shared/viewframe.test.ts",
			"frontend/src/renderer/components/SchemeVolumeView.tsx",
			"frontend/src/renderer/components/SchemePreview.tsx",
			"frontend/src/renderer/components/CameraFrames.tsx",
			"frontend/src/renderer/pages/ScenarioPage/components/ViewpointBlock.tsx",
			"frontend/src/renderer/pages/ScenarioPage/components/ViewpointAgentFacts.tsx",
			"frontend/src/renderer/pages/ScenarioPage/useDetachedCamera.ts",
			"frontend/src/renderer/pages/ScenarioPage/useSchemesOnDemand.ts",
			"frontend/src/renderer/pages/ProductionPage/components/CompositionPanel.tsx",
			"frontend/src/renderer/pages/ProductionPage/composition.ts",
			"internal/scenario/viewpoint.go", "internal/productionworkflow/composition.go",
		},
	},
	{
		Title:    "Разметка песни",
		Docs:     []string{"docs/timing.md", "docs/production-workflow.md#речевые-планы"},
		Packages: []string{"internal/timing", "internal/songtiming", "internal/songml", "internal/speech", "internal/cutspeech"},
		Pages:    []string{"TimingPage"},
		Paths: []string{
			"internal/app/timing.go",
			"frontend/src/shared/lyrics.ts", "frontend/src/shared/timing-sections.ts",
			"frontend/src/shared/timing-validation.ts", "frontend/src/shared/timing-verification.ts",
			"frontend/src/shared/vocals.ts", "frontend/src/shared/song-models.ts",
		},
	},
	{
		Title: "Сценарий",
		Docs:  []string{"docs/scenario-workflow.md"},
		Packages: []string{
			"internal/scenario", "internal/sceneregistry", "internal/scenesave",
			"internal/scenescaffold", "internal/sceneviews", "internal/projectviews",
			"internal/scenarioworkflow", "internal/scenarioapply", "internal/continuitybrief",
			"internal/lintregistry",
		},
		Pages: []string{"ScenarioPage"},
		Paths: []string{
			"internal/app/scenario.go", "internal/app/scenario_workflow.go",
			"frontend/src/shared/scenario-status.ts", "frontend/src/shared/scenario-workflow.ts",
			"frontend/src/shared/scene-editing.ts",
			"frontend/src/renderer/components/RequireScenario.tsx",
			"frontend/src/renderer/components/ScenarioRequired.tsx",
			"frontend/src/renderer/components/ScenesSaveDialog.tsx",
			"frontend/src/renderer/components/StateEditor.tsx", "frontend/src/renderer/components/stateFields.ts",
			"frontend/src/renderer/components/ReferenceAdvicePanel.tsx",
			"frontend/src/renderer/hooks/useReferenceAdvice.ts",
			"resources/skills/ai-clip-scenario", "resources/skills/ai-clip-scenario-check",
			"resources/skills/ai-clip-reference-advice",
		},
	},
	{
		Title: "Производство и приёмка",
		Docs:  []string{"docs/production-workflow.md", "docs/production-map.md"},
		Packages: []string{
			"internal/production", "internal/productionworkflow", "internal/shotworkflow",
			"internal/shotstatus", "internal/regenerateshot", "internal/requestsnapshot",
			"internal/costcheck", "internal/spend", "internal/purchases", "internal/acceptance", "internal/acceptshot", "internal/staticshot",
			"internal/assetpackage", "internal/verifyassetreplay", "internal/videoreview",
			"internal/contactsheet", "internal/checks", "internal/checkassets",
			"internal/checkworkspace",
		},
		Pages: []string{"ProductionPage", "SpendPage", "ChecksPage"},
		Paths: []string{
			"internal/app/production.go", "internal/app/production_workflow.go", "internal/app/videoreview.go",
			"internal/app/spend.go", "internal/app/checks.go",
			"frontend/src/shared/production-workflow.ts", "frontend/src/shared/production-labels.ts",
			"frontend/src/shared/generation-consent.ts", "frontend/src/shared/video-review.ts",
			"frontend/src/renderer/components/SpendChips.tsx",
			"frontend/src/renderer/pages/SettingsPage/components/PurchasesSection.tsx",
			"frontend/src/renderer/pages/SettingsPage/components/PurchaseDialog.tsx",
			"frontend/src/renderer/pages/SettingsPage/usePurchases.ts",
			"frontend/src/renderer/pages/SettingsPage/purchases.ts",
			"resources/skills/ai-clip-scene", "resources/skills/ai-clip-video-review",
		},
	},
	{
		Title: "Аниматик и монтаж",
		Docs:  []string{"docs/montage.md", "docs/effects.md", "resources/templates/project/plan/animatic/README.md"},
		Packages: []string{
			"internal/animatic", "internal/animaticfresh", "internal/animaticcards", "internal/buildanimatic",
			"internal/buildreview", "internal/montage", "internal/applymontage",
			"internal/derivedshot", "internal/derivedworkflow", "internal/deriveshot",
			"internal/exportbundle", "internal/builtoutput", "internal/effects", "internal/shoteffects",
		},
		Pages: []string{"AnimaticPage", "MontagePage", "MontagePlayerPage", "EffectsPage"},
		Paths: []string{
			"internal/app/animatic.go", "internal/app/montage.go", "internal/app/montage_window.go",
			"internal/app/derived.go", "internal/app/effects.go",
			"frontend/src/shared/montage.ts", "frontend/src/shared/montage-window.ts",
			"frontend/src/shared/derived-shot.ts", "frontend/src/shared/effects.ts",
			"frontend/src/renderer/pages/ProductionPage/components/DerivedShotPanel.tsx",
			"frontend/src/renderer/pages/ProductionPage/components/DerivedShotPreview.tsx",
			"frontend/src/renderer/pages/ProductionPage/components/DerivedRecipeFields.tsx",
			"frontend/src/renderer/pages/ProductionPage/components/DerivedShotNotice.tsx",
			"frontend/src/renderer/pages/ProductionPage/useDerivedShot.ts",
			"frontend/src/renderer/pages/ProductionPage/derivedRecipeForm.ts",
			"frontend/src/renderer/pages/ProductionPage/components/FragmentPreviewDialog.tsx",
			"frontend/src/renderer/pages/ProjectPage/components/EditBundleCard.tsx",
		},
	},
	{
		Title: "Агенты и провайдеры медиа",
		Docs: []string{
			"docs/agents.md", "docs/agent-image-limits.md", "docs/development.md#агенты-и-провайдеры-медиа",
			"resources/providers/README.md", "resources/skills/README.md",
		},
		Packages: []string{
			"internal/agents", "internal/promptlog", "internal/providers", "internal/providers/agentexec",
			"internal/providers/codex", "internal/providers/kling", "internal/providers/kling/mcp",
			"internal/providers/kling/cmd/klingprobe",
			"internal/mediaproviders", "internal/mediaadapters", "internal/mediaapi",
			"internal/mediarequest", "internal/mediatest", "internal/mediatest/scenario",
			"internal/mediafile", "internal/savedlooks",
		},
		Pages: []string{"SettingsPage"},
		Paths: []string{
			"internal/app/agents.go", "internal/app/providers.go", "internal/app/promptlog.go",
			"internal/app/saved_looks.go",
			"frontend/src/shared/agent-providers.ts", "frontend/src/shared/agents.ts",
			"frontend/src/shared/ai-access.ts", "frontend/src/shared/media-providers.ts",
			"frontend/src/shared/generation-settings.ts", "frontend/src/shared/resolution.ts",
			"frontend/src/shared/saved-looks.ts",
			"frontend/src/renderer/components/AgentButton.tsx", "frontend/src/renderer/components/AgentIcon.tsx",
			"frontend/src/renderer/components/AgentJobCard.tsx",
			"frontend/src/renderer/components/AgentRetryDialog.tsx",
			"frontend/src/renderer/components/AiButton.tsx", "frontend/src/renderer/components/AiProblemAlert.tsx",
			"frontend/src/renderer/components/SavedLookChip.tsx",
			"frontend/src/renderer/hooks/useAgentJobs.ts", "frontend/src/renderer/hooks/agentEvents.ts",
			"frontend/src/renderer/hooks/useAiActionProblem.ts", "frontend/src/renderer/hooks/useSavedLooks.ts",
			"frontend/src/renderer/assets/agents",
			"resources/providers",
		},
	},
	{
		Title:    "Встроенные ресурсы",
		Docs:     []string{"resources/README.md", "resources/skills/README.md", "docs/development.md#встроенные-ресурсы"},
		Packages: []string{"resources"},
		Paths:    []string{"resources/skills", "resources/fonts"},
	},
	{
		Title: "Инструменты комплекса, семантика форматов и эталоны",
		Docs: []string{
			"docs/development.md#инструменты-комплекса", "docs/development.md#тестовые-данные",
			"testdata/golden/README.md", "testdata/README.md",
		},
		Packages: []string{
			"internal/tools", "internal/toolrt", "internal/toolregex", "internal/toolsubcmd", "internal/toolcli",
			"internal/dynvalue", "internal/golden", "internal/texttest",
		},
		Paths: []string{"internal/app/tools.go", "testdata"},
	},
	{
		Title: "Сборка, проверки репозитория и поставки",
		Docs: []string{
			"docs/development.md#команды", "docs/development.md#поставки", "AGENTS.md#документация-и-код",
			"packaging/README.md", "packaging/windows/README.md",
			"dev-skills/songframe-build/SKILL.md", "dev-skills/songframe-release/SKILL.md",
		},
		Packages: []string{"scripts/packtool", "scripts/appimage-bootstrap", "internal/repodocs"},
		Paths: []string{
			"Taskfile.yml", ".github", "scripts", "packaging",
			"component_smoke.go", "update_smoke.go", "resources/icon.png", "resources/icon.ico",
		},
	},
}
