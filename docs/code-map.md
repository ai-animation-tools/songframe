# Карта кода

<!-- Сгенерировано `wails3 task docs:map` из internal/repodocs/areas.go, комментариев `// Package` и описаний страниц. Не править вручную. -->

Карта показывает, где лежит код каждой области и какие документы ей принадлежат. После изменения поведения области обновите её документы в том же коммите (правило «Документация и код» в [AGENTS.md](../AGENTS.md)). Назначение пакета — первое предложение его комментария `// Package`, страницы — комментария её компонента: чтобы поправить описание, правьте комментарий и перегенерируйте карту. Под таблицами области — её файлы в чужих каталогах: сервисы и окна пакета `internal/app`, общие модули `frontend/src/shared`, общие компоненты, хуки и части чужих страниц; такой файл может стоять в двух областях.

## Точка входа и граница Wails

Документы: [docs/development.md#точка-входа](development.md#точка-входа), [docs/development.md#wails-сервисы](development.md#wails-сервисы), [docs/development.md#нативные-проверки-окна](development.md#нативные-проверки-окна).

| Пакет | Назначение |
| --- | --- |
| [`.`](../main.go) | SongFrame запускает Wails-приложение со встроенным React frontend: восстанавливает прерванные многофайловые операции, собирает менеджеры и Wails-сервисы и открывает окно; флаги --smoke, --native-check-*, --component-smoke-* и --update-smoke-* включают проверки поставки без обычного сеанса. |
| [`internal/app`](../internal/app) | Граница Wails: сервисы, через которые renderer вызывает предметные пакеты, и нативная обвязка окна — отдельные окна плеера монтажа и вида из камеры, значок, привязки клавиш GTK4, перетаскивание файлов, уведомления и отчёты проверок --smoke и --native-check. |
| [`internal/wire`](../internal/wire) | Готовит ответы Wails-сервисов к TS-контракту. |

Сервисы и окна в `internal/app`: [`internal/app/app.go`](../internal/app/app.go), [`internal/app/native.go`](../internal/app/native.go), [`internal/app/native_check.go`](../internal/app/native_check.go), [`internal/app/smoke.go`](../internal/app/smoke.go), [`internal/app/detached_window.go`](../internal/app/detached_window.go), [`internal/app/detached_window_linux.go`](../internal/app/detached_window_linux.go), [`internal/app/detached_window_other.go`](../internal/app/detached_window_other.go), [`internal/app/detached_window_place.go`](../internal/app/detached_window_place.go), [`internal/app/edit_keys_linux.go`](../internal/app/edit_keys_linux.go), [`internal/app/edit_keys_other.go`](../internal/app/edit_keys_other.go), [`internal/app/icon_linux.go`](../internal/app/icon_linux.go), [`internal/app/icon_other.go`](../internal/app/icon_other.go).

Ещё: [`scripts/make-media-fixtures.sh`](../scripts/make-media-fixtures.sh).

## Контракт window.api и каркас интерфейса

Документы: [docs/development.md#контракт-windowapi](development.md#контракт-windowapi), [docs/development.md#интерфейс](development.md#интерфейс), [docs/ui/README.md](ui/README.md), [docs/ui/structure.md](ui/structure.md), [docs/ui/layout.md](ui/layout.md), [docs/ui/theme.md](ui/theme.md), [docs/ui/texts.md](ui/texts.md), [docs/ui/storybook.md](ui/storybook.md), [dev-skills/songframe-ui/SKILL.md](../dev-skills/songframe-ui/SKILL.md), [testdata/contracts/README.md](../testdata/contracts/README.md).

| Страница | Назначение |
| --- | --- |
| [`HelpPage`](../frontend/src/renderer/pages/HelpPage/HelpPage.tsx) | Справка доступна без проекта: объяснения ищутся по названиям, синонимам и содержанию. |
| [`NativeCheckPage`](../frontend/src/renderer/pages/NativeCheckPage/NativeCheckPage.tsx) | Служебная страница режима --native-check: прогоняет в WebView воспроизведение синтетических медиа, HTTP Range медиасервера, чтение копии проекта, второе окно, окно плеера монтажа и переход из уведомления. |
| [`NativePreviewPage`](../frontend/src/renderer/pages/NativePreviewPage/NativePreviewPage.tsx) | Служебное второе окно нативной проверки (--native-check): получает медиа из Go по session, сообщает loadedmetadata (preview:ready) и закрывается через Go. |

Общие модули `frontend/src/shared`: [`frontend/src/shared/api.ts`](../frontend/src/shared/api.ts), [`frontend/src/shared/types.ts`](../frontend/src/shared/types.ts), [`frontend/src/shared/detached-window.ts`](../frontend/src/shared/detached-window.ts), [`frontend/src/shared/notifications.ts`](../frontend/src/shared/notifications.ts), [`frontend/src/shared/texts`](../frontend/src/shared/texts), [`frontend/src/shared/testing`](../frontend/src/shared/testing).

Интерфейс вне страниц области: [`frontend/src/platform`](../frontend/src/platform), [`frontend/src/renderer/main.tsx`](../frontend/src/renderer/main.tsx), [`frontend/src/renderer/App.tsx`](../frontend/src/renderer/App.tsx), [`frontend/src/renderer/state.tsx`](../frontend/src/renderer/state.tsx), [`frontend/src/renderer/navigation.ts`](../frontend/src/renderer/navigation.ts), [`frontend/src/renderer/theme.tsx`](../frontend/src/renderer/theme.tsx), [`frontend/src/renderer/theme-palette.ts`](../frontend/src/renderer/theme-palette.ts), [`frontend/src/renderer/format.ts`](../frontend/src/renderer/format.ts), [`frontend/src/renderer/network.ts`](../frontend/src/renderer/network.ts), [`frontend/src/renderer/file-filters.ts`](../frontend/src/renderer/file-filters.ts), [`frontend/src/renderer/components`](../frontend/src/renderer/components), [`frontend/src/renderer/hooks`](../frontend/src/renderer/hooks), [`frontend/src/renderer/testing`](../frontend/src/renderer/testing), [`frontend/.storybook`](../frontend/.storybook), [`frontend/tests`](../frontend/tests).

Ещё: [`scripts/bindings.sh`](../scripts/bindings.sh), [`testdata/contracts`](../testdata/contracts).

## Инфраструктура приложения

Документы: [docs/development.md#процессы-задания-и-запись-файлов](development.md#процессы-задания-и-запись-файлов), [docs/development.md#каталог-состояния](development.md#каталог-состояния), [docs/development.md#компоненты](development.md#компоненты), [internal/components/README.md](../internal/components/README.md), [internal/components/fixtures/README.md](../internal/components/fixtures/README.md), [internal/jobs/testdata/README.md](../internal/jobs/testdata/README.md), [packaging/README.md#обновление-из-приложения](../packaging/README.md#обновление-из-приложения).

| Пакет | Назначение |
| --- | --- |
| [`internal/store`](../internal/store) | Определяет постоянный каталог состояния приложения и хранит в нём текущий проект, историю открытых проектов и локальные привязки папок предыдущих клипов. |
| [`internal/diagnostics`](../internal/diagnostics) | Хранит журнал приложения и признак штатного завершения в каталоге состояния и по нему сообщает о прошлом сбое. |
| [`internal/process`](../internal/process) | Единственный путь запуска внешних программ SongFrame (FFmpeg, ffprobe, агенты). |
| [`internal/jobs`](../internal/jobs) | Общий менеджер длительных заданий приложения: отправка и ожидание генерации, приёмка, сборки, проверки, загрузка моделей. |
| [`internal/projectfs`](../internal/projectfs) | Записывает файлы проекта и локального состояния атомарно и решает, разрешена ли запись в проект. |
| [`internal/filedigest`](../internal/filedigest) | Считает SHA-256 файлов проекта с кэшем в памяти процесса. |
| [`internal/media`](../internal/media) | Отдаёт разрешённые приложением файлы системному WebView через loopback. |
| [`internal/desktop`](../internal/desktop) | Открывает файлы и папки системными средствами, читает небольшие тексты, выбранные пользователем, и находит папку загрузок для файлов вне клипа. |
| [`internal/trash`](../internal/trash) | Перемещает файлы и папки в корзину ОС вместо безвозвратного удаления. |
| [`internal/components`](../internal/components) | Обнаруживает, проверяет и устанавливает производственные зависимости (FFmpeg/ffprobe, ONNX Runtime и модели) по их закреплённому составу. |
| [`internal/mediacmd`](../internal/mediacmd) | Запускает FFmpeg/ffprobe для локальной обработки медиа: инструментов (accept_shot, apply_montage, build_animatic, build_review, contact_sheet, cut_speech, derive_shot), рендера эффектов и кадров производства. |
| [`internal/appversion`](../internal/appversion) | Хранит версию собранного приложения. |
| [`internal/updates`](../internal/updates) | Обновляет приложение по явному действию пользователя: читает последний выпуск публичного репозитория на GitHub, скачивает пакет своей поставки и сверяет его с digest SHA-256 и размером из GitHub API — тем же, что проверяет публикация выпуска. |
| [`internal/plural`](../internal/plural) | Согласует русское существительное с числом для текстов, которые Go отдаёт интерфейсу и пишет в файлы проекта: 1 кадр, 2 кадра, 5 кадров. |
| [`internal/drafts`](../internal/drafts) | Хранит черновики несохранённых правок страниц «Схемы» и «Сценарий» (документ целиком, включая расстановку точки съёмки) в каталоге состояния приложения, а не в папке проекта: такие правки переживают падение или закрытие программы и не попадают в Git клипа. |

| Страница | Назначение |
| --- | --- |
| [`JobsPage`](../frontend/src/renderer/pages/JobsPage/JobsPage.tsx) | Журнал заданий: общая хронология заданий агентов и инструментов по проектам — состояние, журнал, отмена и повтор задания агента, предупреждение о сбое прошлого сеанса и сохранение отчёта диагностики. |
| [`ComponentsPage`](../frontend/src/renderer/pages/ComponentsPage/ComponentsPage.tsx) | Компоненты: состояние FFmpeg/ffprobe, ONNX Runtime и моделей, их установка кнопкой или выбор уже имеющихся. |

Сервисы и окна в `internal/app`: [`internal/app/shell.go`](../internal/app/shell.go), [`internal/app/jobs.go`](../internal/app/jobs.go), [`internal/app/components.go`](../internal/app/components.go), [`internal/app/component_connect.go`](../internal/app/component_connect.go), [`internal/app/component_picker.go`](../internal/app/component_picker.go), [`internal/app/updates.go`](../internal/app/updates.go).

Общие модули `frontend/src/shared`: [`frontend/src/shared/components.ts`](../frontend/src/shared/components.ts), [`frontend/src/shared/updates.ts`](../frontend/src/shared/updates.ts), [`frontend/src/shared/drafts.ts`](../frontend/src/shared/drafts.ts), [`frontend/src/shared/plural.ts`](../frontend/src/shared/plural.ts).

Интерфейс вне страниц области: [`frontend/src/renderer/diagnostics.ts`](../frontend/src/renderer/diagnostics.ts), [`frontend/src/renderer/hooks/useDraftBackup.ts`](../frontend/src/renderer/hooks/useDraftBackup.ts), [`frontend/src/renderer/components/DraftRestoreAlert.tsx`](../frontend/src/renderer/components/DraftRestoreAlert.tsx), [`frontend/src/renderer/assets/components`](../frontend/src/renderer/assets/components).

## Проект и исходники

Документы: [dev-skills/songframe-project-contract/SKILL.md](../dev-skills/songframe-project-contract/SKILL.md), [resources/templates/project/README.md](../resources/templates/project/README.md), [resources/templates/project/plan/README.md](../resources/templates/project/plan/README.md), [resources/templates/project/source/README.md](../resources/templates/project/source/README.md), [docs/scenario-workflow.md#сохранение-и-пересчёт-границ](scenario-workflow.md#сохранение-и-пересчёт-границ).

| Пакет | Назначение |
| --- | --- |
| [`internal/project`](../internal/project) | Содержит общие сведения о папке проекта, которые нужны нескольким областям: описание медиафайла для медиасервера, распознавание незавершённых многофайловых публикаций и понятные тексты файловых ошибок внутри папки проекта (FileProblem). |
| [`internal/projectfile`](../internal/projectfile) | Владеет правкой маркера проекта plan/project.json: переименование и редактируемая часть настроек — название, имя MP4 аниматика, постоянные инструкции агенту и блок generation, — а также чтением частоты кадров проекта fps (framerate.go), которая задаётся при создании и не редактируется. |
| [`internal/newproject`](../internal/newproject) | Создаёт папку клипа из встроенного шаблона: проверка формы «Новый проект», копирование шаблона с подстановкой плейсхолдеров и необязательный git init с Git LFS. |
| [`internal/projectgit`](../internal/projectgit) | Точки сохранения проекта клипа в Git: статус несохранённого по разделам приложения, коммит всех изменений («Сохранить точку»), автоматическая точка перед крупной операцией, история точек, возврат раздела-источника к точке и сравнение сценария с ней. |
| [`internal/status`](../internal/status) | Вычисляет состояние проекта из файлов его папки (projects.status). |
| [`internal/sources`](../internal/sources) | Читает опись исходников source/manifest.json, встроенную обложку MP3 из ID3 (track_cover.go) без записи и строит подписи изображений референсов (labels.go), которыми их называют страница «Кастинг», проверка сценария и задания производства. |
| [`internal/sourceedit`](../internal/sourceedit) | Ведёт форму «Исходники»: просмотр, проверку и сохранение трека, текста песни, идеи, обложки и референсов в source/ вместе с описью source/manifest.json. |
| [`internal/sourceinputs`](../internal/sourceinputs) | Вычисляет отпечаток содержательных входов описи исходников. |
| [`internal/referenceimage`](../internal/referenceimage) | Согласует запись референсов исходников и сущностей кастинга: они делят одни файлы в source/, поэтому их запись согласуется здесь, а не в internal/sourceedit (форма «Исходники») или internal/cast (документ кастинга). |
| [`internal/cast`](../internal/cast) | Читает, проверяет и сохраняет кастинг plan/cast.json: сущности проекта нужны вычислениям (начальное состояние сущностей входит в отпечаток постановки каждого плана) и странице кастинга. |
| [`internal/castregistry`](../internal/castregistry) | Читает кастинг для инструментов tools.run (scene_scaffold, lint_registry, continuity_brief) и общей для них проверки сценария internal/sceneregistry: загрузка (Load), проверка (Validate), проекция описаний из source/manifest.json, начальные состояния (InitialStates) и карта референсов (References). |
| [`internal/covergen`](../internal/covergen) | Генерирует изображения референсов и хранит попытки в архиве проекта. |

| Страница | Назначение |
| --- | --- |
| [`ProjectsPage`](../frontend/src/renderer/pages/ProjectsPage/ProjectsPage.tsx) | Выбор проекта: история открытых папок, открытие любой папки, переход к созданию нового. |
| [`NewProjectPage`](../frontend/src/renderer/pages/NewProjectPage/NewProjectPage.tsx) | Создание проекта: название, полный путь новой папки, имя MP4 и частота кадров; папка создаётся из шаблона, Git используется при наличии. |
| [`ProjectPage`](../frontend/src/renderer/pages/ProjectPage/ProjectPage.tsx) | Обзор проекта: состояние, проблемы и следующий шаг, точки сохранения Git, расход клипа, пакет для монтажёра и настройки проекта (название, имя MP4, генерация, инструкции агенту). |
| [`SourcesPage`](../frontend/src/renderer/pages/SourcesPage/SourcesPage.tsx) | Исходники проекта: трек, текст песни, идея, обложка и референсы. |
| [`CastPage`](../frontend/src/renderer/pages/CastPage/CastPage.tsx) | Кастинг: сущности клипа, их изображения из исходников, роль, внешность и начальное состояние. |

Сервисы и окна в `internal/app`: [`internal/app/project.go`](../internal/app/project.go), [`internal/app/project_edit.go`](../internal/app/project_edit.go), [`internal/app/project_history.go`](../internal/app/project_history.go), [`internal/app/sources.go`](../internal/app/sources.go), [`internal/app/scenario.go`](../internal/app/scenario.go), [`internal/app/cover.go`](../internal/app/cover.go), [`internal/app/reference_images.go`](../internal/app/reference_images.go).

Общие модули `frontend/src/shared`: [`frontend/src/shared/video.ts`](../frontend/src/shared/video.ts), [`frontend/src/shared/cover-generation.ts`](../frontend/src/shared/cover-generation.ts), [`frontend/src/shared/reference-image-generation.ts`](../frontend/src/shared/reference-image-generation.ts).

Интерфейс вне страниц области: [`frontend/src/renderer/components/ImageGenerateButton.tsx`](../frontend/src/renderer/components/ImageGenerateButton.tsx), [`frontend/src/renderer/components/ImageGenerateDialog.tsx`](../frontend/src/renderer/components/ImageGenerateDialog.tsx), [`frontend/src/renderer/components/ReferenceImageComposer.tsx`](../frontend/src/renderer/components/ReferenceImageComposer.tsx), [`frontend/src/renderer/components/castRoutes.ts`](../frontend/src/renderer/components/castRoutes.ts), [`frontend/src/renderer/hooks/useImageGeneration.ts`](../frontend/src/renderer/hooks/useImageGeneration.ts), [`frontend/src/renderer/hooks/useReferenceImageComposer.ts`](../frontend/src/renderer/hooks/useReferenceImageComposer.ts), [`frontend/src/renderer/hooks/useReferenceImageSupports.ts`](../frontend/src/renderer/hooks/useReferenceImageSupports.ts), [`frontend/src/renderer/hooks/referenceImageOptions.ts`](../frontend/src/renderer/hooks/referenceImageOptions.ts).

Ещё: [`resources/templates/project`](../resources/templates/project).

## Схемы локаций

Документы: [docs/schemes.md](schemes.md).

| Пакет | Назначение |
| --- | --- |
| [`internal/schemes`](../internal/schemes) | Читает, проверяет и сохраняет схемы локаций plan/schemes.json: вид сверху, нарисованный именованными фигурами в метрах, с необязательным объёмом объектов. |
| [`internal/viewframe`](../internal/viewframe) | Считает факты кадра точки съёмки плана: кто из героев и что из объектов схемы локации попадает в кадр, где по горизонтали, на каком расстоянии, какую часть высоты кадра занимает фигура и что её заслоняет. |

| Страница | Назначение |
| --- | --- |
| [`SchemesPage`](../frontend/src/renderer/pages/SchemesPage/SchemesPage.tsx) | Страница «Схемы»: локации кастинга слева, схемы выбранной локации справа. |
| [`CameraViewPage`](../frontend/src/renderer/pages/CameraViewPage/CameraViewPage.tsx) | Отдельное окно вида из камеры: кадры точки съёмки, присланные картой плана из основного окна, и зум объектива. |

Сервисы и окна в `internal/app`: [`internal/app/schemes.go`](../internal/app/schemes.go), [`internal/app/camera_window.go`](../internal/app/camera_window.go).

Общие модули `frontend/src/shared`: [`frontend/src/shared/schemes.ts`](../frontend/src/shared/schemes.ts), [`frontend/src/shared/scheme-presets.ts`](../frontend/src/shared/scheme-presets.ts), [`frontend/src/shared/scheme-editing.ts`](../frontend/src/shared/scheme-editing.ts), [`frontend/src/shared/scheme-canvas.ts`](../frontend/src/shared/scheme-canvas.ts), [`frontend/src/shared/scheme-volume.ts`](../frontend/src/shared/scheme-volume.ts), [`frontend/src/shared/camera3d.ts`](../frontend/src/shared/camera3d.ts), [`frontend/src/shared/viewpoint.ts`](../frontend/src/shared/viewpoint.ts), [`frontend/src/shared/viewpoint-camera.ts`](../frontend/src/shared/viewpoint-camera.ts), [`frontend/src/shared/camera-window.ts`](../frontend/src/shared/camera-window.ts), [`frontend/src/shared/viewframe.ts`](../frontend/src/shared/viewframe.ts), [`frontend/src/shared/viewframe.test.ts`](../frontend/src/shared/viewframe.test.ts).

Интерфейс вне страниц области: [`frontend/src/renderer/components/SchemeVolumeView.tsx`](../frontend/src/renderer/components/SchemeVolumeView.tsx), [`frontend/src/renderer/components/SchemePreview.tsx`](../frontend/src/renderer/components/SchemePreview.tsx), [`frontend/src/renderer/components/CameraFrames.tsx`](../frontend/src/renderer/components/CameraFrames.tsx), [`frontend/src/renderer/pages/ScenarioPage/components/ViewpointBlock.tsx`](../frontend/src/renderer/pages/ScenarioPage/components/ViewpointBlock.tsx), [`frontend/src/renderer/pages/ScenarioPage/components/ViewpointAgentFacts.tsx`](../frontend/src/renderer/pages/ScenarioPage/components/ViewpointAgentFacts.tsx), [`frontend/src/renderer/pages/ScenarioPage/useDetachedCamera.ts`](../frontend/src/renderer/pages/ScenarioPage/useDetachedCamera.ts), [`frontend/src/renderer/pages/ScenarioPage/useSchemesOnDemand.ts`](../frontend/src/renderer/pages/ScenarioPage/useSchemesOnDemand.ts), [`frontend/src/renderer/pages/ProductionPage/components/CompositionPanel.tsx`](../frontend/src/renderer/pages/ProductionPage/components/CompositionPanel.tsx), [`frontend/src/renderer/pages/ProductionPage/composition.ts`](../frontend/src/renderer/pages/ProductionPage/composition.ts).

Ещё: [`internal/scenario/viewpoint.go`](../internal/scenario/viewpoint.go), [`internal/productionworkflow/composition.go`](../internal/productionworkflow/composition.go).

## Разметка песни

Документы: [docs/timing.md](timing.md), [docs/production-workflow.md#речевые-планы](production-workflow.md#речевые-планы).

| Пакет | Назначение |
| --- | --- |
| [`internal/timing`](../internal/timing) | Ведёт разметку песни plan/audio/timing.json: разбор текста source/text.md, вид для редактора таймингов, проверку и сохранение ручной разметки и сборку черновика после автоматической разметки. |
| [`internal/songtiming`](../internal/songtiming) | Локальная автоматическая разметка трека: кэш выделенного вокала вне проекта, задания выделения вокала и CTC-выравнивания и загрузка нужных компонентов. |
| [`internal/songml`](../internal/songml) | Выполняет ML-часть разметки песни: выделение вокала Voc FT (MDX-Net) и глобальное CTC-выравнивание известного текста в режиме margin/adaptive. |
| [`internal/speech`](../internal/speech) | Описывает речевые планы: строки песни в окне плана для выбора границ среза липсинка и подготовленный точный WAV пакета (audio/speech.wav и его рецепт audio/audio-recipe.json, которые режет штатный cut_speech). |
| [`internal/cutspeech`](../internal/cutspeech) | Вырезает точный WAV липсинка и его рецепт audio-recipe.json из исходной песни проекта (инструмент cut_speech). |

| Страница | Назначение |
| --- | --- |
| [`TimingPage`](../frontend/src/renderer/pages/TimingPage/TimingPage.tsx) | Редактор таймингов: волна трека с плеером, автоматическая разметка (выделение вокала и выравнивание текста), ручная правка строк и частей песни и сохранение подтверждённых на слух строк. |

Сервисы и окна в `internal/app`: [`internal/app/timing.go`](../internal/app/timing.go).

Общие модули `frontend/src/shared`: [`frontend/src/shared/lyrics.ts`](../frontend/src/shared/lyrics.ts), [`frontend/src/shared/timing-sections.ts`](../frontend/src/shared/timing-sections.ts), [`frontend/src/shared/timing-validation.ts`](../frontend/src/shared/timing-validation.ts), [`frontend/src/shared/timing-verification.ts`](../frontend/src/shared/timing-verification.ts), [`frontend/src/shared/vocals.ts`](../frontend/src/shared/vocals.ts), [`frontend/src/shared/song-models.ts`](../frontend/src/shared/song-models.ts).

## Сценарий

Документы: [docs/scenario-workflow.md](scenario-workflow.md).

| Пакет | Назначение |
| --- | --- |
| [`internal/scenario`](../internal/scenario) | Читает, проверяет и сохраняет сценарий plan/scenes.json для страницы «Сценарий» (вид, части песни, точка съёмки, врезка непрерывности) и вычисляет по нему состояния сущностей по state_from (ResolveStates) и отпечатки постановки планов (SceneFingerprints). |
| [`internal/sceneregistry`](../internal/sceneregistry) | Проверяет сценарий и проект для инструментов tools.run: единственный источник постановки и монтажного времени инструментов. |
| [`internal/scenesave`](../internal/scenesave) | Сохраняет сценарий с учётом производства: определяет, какие планы меняют отпечаток постановки при сохранении черновика или возврате сценария к точке Git, почему и как это повлияет на приёмку. |
| [`internal/scenescaffold`](../internal/scenescaffold) | Строит детерминированный каркас планов сценария (инструмент scene_scaffold) по частям песни сохранённого сценария plan/scenes.json, разметке трека (plan/audio/timing.json), тексту песни и кастингу. |
| [`internal/sceneviews`](../internal/sceneviews) | Обновляет и проверяет производные представления сценария (инструмент update_scene_views): документы internal/projectviews, PNG-карточки аниматика plan/animatic/cards/<план>.png (и .last.png последней опоры) и их квитанцию plan/animatic/cards/manifest.json. |
| [`internal/projectviews`](../internal/projectviews) | Строит производные Markdown/JSON-представления сценария и технических комплектов — монтажный список, раскадровка, индекс комплектов assets, ROADMAP с готовностью, справочник визуальных правил с речевыми планами, README комплектов и таблица разметки трека. |
| [`internal/scenarioworkflow`](../internal/scenarioworkflow) | Проверяет готовность сюжета, кастинга и подробных планов (story_inputs.go, cast_inputs.go, scenes_inputs.go), читает документы и выбранные изображения предыдущих клипов без записи (previous.go), сохраняет их список в текущем проекте (previous_save.go), сверяет основу предложения (proposal_basis.go), хранит редакции и попытки доработки (revisions.go), публикует сюжет и кастинг отдельно от постановки (story_editor.go, cast_proposal.go, cast_editor.go) и ведёт задания агента по сценарию (plan_task.go, plan_proposal.go): сценарный проход (предложение кастинга и частей, планов или доработки выбранных планов, его разбор и проверка, утверждения пары и сцен и применение одной транзакцией), проверку сценария с отчётом в plan/scenario-check.json и исправлением её проблем (check.go, check_fixes.go), рекомендации по референсам (advice.go) и таблицу «Сущности по планам» страницы «Кастинг» (entity_shots.go). |
| [`internal/scenarioapply`](../internal/scenarioapply) | Хранилище многофайловой публикации семейства «сценарий» (кастинг, сценарий, исходники, производные виды, полный аниматик, принятые комплекты и ручные результаты попыток) с журналом и восстановлением после сбоя. |
| [`internal/continuitybrief`](../internal/continuitybrief) | Строит врезку непрерывности для плана (инструмент continuity_brief): состояние мира и сущностей плана словами на первый или последний кадр и чек-лист «да или нет» для проверки полученного изображения. |
| [`internal/lintregistry`](../internal/lintregistry) | Проверяет plan/scenes.json, кастинг, описание, комплекты assets, файл принятия и рабочие пакеты по встроенным JSON-схемам (подмножество JSON Schema) и правилам владения сведениями (хроника принятий и технические рецепты не хранятся в постановке), а также предупреждает о состоянии обстановки, унаследованном через смену места (stale_state.go). |

| Страница | Назначение |
| --- | --- |
| [`ScenarioPage`](../frontend/src/renderer/pages/ScenarioPage/ScenarioPage.tsx) | Страница сценария: общий черновик сценария и списка предыдущих клипов, проходы агента по сценарию, проверка сценария агентом и сохранение с учётом производства. |

Сервисы и окна в `internal/app`: [`internal/app/scenario.go`](../internal/app/scenario.go), [`internal/app/scenario_workflow.go`](../internal/app/scenario_workflow.go).

Общие модули `frontend/src/shared`: [`frontend/src/shared/scenario-status.ts`](../frontend/src/shared/scenario-status.ts), [`frontend/src/shared/scenario-workflow.ts`](../frontend/src/shared/scenario-workflow.ts), [`frontend/src/shared/scene-editing.ts`](../frontend/src/shared/scene-editing.ts).

Интерфейс вне страниц области: [`frontend/src/renderer/components/RequireScenario.tsx`](../frontend/src/renderer/components/RequireScenario.tsx), [`frontend/src/renderer/components/ScenarioRequired.tsx`](../frontend/src/renderer/components/ScenarioRequired.tsx), [`frontend/src/renderer/components/ScenesSaveDialog.tsx`](../frontend/src/renderer/components/ScenesSaveDialog.tsx), [`frontend/src/renderer/components/StateEditor.tsx`](../frontend/src/renderer/components/StateEditor.tsx), [`frontend/src/renderer/components/stateFields.ts`](../frontend/src/renderer/components/stateFields.ts), [`frontend/src/renderer/components/ReferenceAdvicePanel.tsx`](../frontend/src/renderer/components/ReferenceAdvicePanel.tsx), [`frontend/src/renderer/hooks/useReferenceAdvice.ts`](../frontend/src/renderer/hooks/useReferenceAdvice.ts).

Промпты агента: [`resources/skills/ai-clip-scenario`](../resources/skills/ai-clip-scenario), [`resources/skills/ai-clip-scenario-check`](../resources/skills/ai-clip-scenario-check), [`resources/skills/ai-clip-reference-advice`](../resources/skills/ai-clip-reference-advice).

## Производство и приёмка

Документы: [docs/production-workflow.md](production-workflow.md), [docs/production-map.md](production-map.md).

| Пакет | Назначение |
| --- | --- |
| [`internal/production`](../internal/production) | Ведёт страницу «Производство» и данные страницы «Расход»: вид планов и рабочих пакетов по файлам проекта, решения пользователя (через shot_workflow), согласование стоимости и платную отправку зафиксированного запроса, получение результата или загрузку своего и ручного, сборку плана из опор, приёмку в assets и смену участка принятого плана, повтор по сохранённому запросу и расход планов. |
| [`internal/productionworkflow`](../internal/productionworkflow) | Ведёт попытку плана до запроса генерации: способ попытки (по опорам, по референсам, правка готового видео, своё видео, ручная генерация), предложения агента для описания, опор, видеопромпта и запроса, свои тексты и опоры пользователя, снимок композиции и сохранённые образы героев. |
| [`internal/shotworkflow`](../internal/shotworkflow) | Ведёт workflow.json рабочего пакета одного плана (инструмент shot_workflow): создание, план опор, кандидаты и принятие опор, промпт, вопросы и ответы приложения, этапы, image-ветка платных опор, перенос в очередь plan/awaiting и проверка целостности. |
| [`internal/shotstatus`](../internal/shotstatus) | Считает статусы планов (инструмент shot_status) по сценарию, выбранным комплектам assets, очереди plan/awaiting и рабочим попыткам plan/batches; кандидат next, таблица для человека, JSON для приложения и проверка независимости партии планов (--independent). |
| [`internal/regenerateshot`](../internal/regenerateshot) | Повторяет генерацию плана по сохранённому запросу без нового согласования (инструмент regenerate_shot). |
| [`internal/requestsnapshot`](../internal/requestsnapshot) | Готовит неизменяемый запрос генерации локально, без отправки: снимок спецификации, промпта и входов в новой папке попытки и атомарная запись его JSON. |
| [`internal/costcheck`](../internal/costcheck) | Оценивает стоимость запроса генерации и сверяет её с остатком кредитов до таблицы согласования (check), а после отправки записывает фактический расход наблюдением (learn); это инструмент cost_check. |
| [`internal/spend`](../internal/spend) | Ведёт журнал расходов проекта plan/spend.json — платные отправки планов и «Кастинга», стоимость материалов, созданных вне приложения, и строки расхода без плана — и считает по нему расход плана. |
| [`internal/purchases`](../internal/purchases) | Хранит покупки пользователя у сервисов генерации и оценивает по ним расход в долларах по средней цене баланса. |
| [`internal/acceptance`](../internal/acceptance) | Определяет, какие комплекты assets/shots/Mxx приняты по текущей постановке. |
| [`internal/acceptshot`](../internal/acceptshot) | Принимает результат плана в комплект assets/shots/Mxx по контракту assets (инструмент accept_shot), меняет участок уже принятого плана (Recut) и даёт общие шаги приёмки плану из опор (internal/staticshot). |
| [`internal/staticshot`](../internal/staticshot) | Производство плана «Сборка из опор» (scene.static_shot): после утверждения опор попытки план собирается локально из опор-состояний (internal/effects) вместо видеопромпта и платного запроса, а принятый предпросмотр становится комплектом assets/shots/Mxx вида static_video. |
| [`internal/assetpackage`](../internal/assetpackage) | Проверяет комплект принятого ассета и разрешает его файлы. |
| [`internal/verifyassetreplay`](../internal/verifyassetreplay) | Проверяет воспроизведение всех принятых комплектов планов из индекса assets/shots/manifest.json (инструмент verify_asset_replay). |
| [`internal/videoreview`](../internal/videoreview) | Проверяет полученное видео агентом: кадры по PTS, сверка с утверждёнными опорами и отчёт с наблюдениями (videoReview.view/start/cancel). |
| [`internal/contactsheet`](../internal/contactsheet) | Собирает техническую сводку полученного видео для быстрого просмотра (инструмент contact_sheet). |
| [`internal/dashboard`](../internal/dashboard) | Собирает дашборд сцен: по каждому плану сценария собирается всё, что о нём известно в проекте, в одну карточку: постановка и строка песни, положение на шкале, комплект в assets (оригинал против принятого монтажа, рецепт, промпт, входы), пакеты с опорами (production.ViewProduction), карточка аниматика, состояние героев до и после (scenario.ProjectBrief). |
| [`internal/checks`](../internal/checks) | Запускает проверки проекта (checks.list/run/runAll) заданиями общего менеджера с журналом и кодом завершения. |
| [`internal/checkassets`](../internal/checkassets) | Проверяет все выбранные комплекты assets/shots/M*/manifest.json проекта (assetpackage.ValidatePackage) и печатает сводку по их числу. |
| [`internal/checkworkspace`](../internal/checkworkspace) | Проверяет согласованность рабочего дерева проекта после приёмки: карточки и квитанция карточек, лишние пакеты plan/batches и plan/awaiting, пустые папки; готовые экспорты, пробы и материалы ручного монтажа не считаются остатками. |

| Страница | Назначение |
| --- | --- |
| [`ProductionPage`](../frontend/src/renderer/pages/ProductionPage/ProductionPage.tsx) | Производство: список планов и путь выбранного плана с решениями, просмотром материалов запроса и подтверждением платной отправки. |
| [`ScenesPage`](../frontend/src/renderer/pages/ScenesPage/ScenesPage.tsx) | Дашборд сцен: сводка, шкала, сетка карточек, подробности плана (постановка и состояние до и после) и отбор сцен для ручного монтажа. |
| [`SpendPage`](../frontend/src/renderer/pages/SpendPage/SpendPage.tsx) | «Расход»: деньги клипа по журналу расходов. |
| [`ChecksPage`](../frontend/src/renderer/pages/ChecksPage/ChecksPage.tsx) | Панель проверок: инструменты комплекса, проба стыков и текущие результаты. |

Сервисы и окна в `internal/app`: [`internal/app/production.go`](../internal/app/production.go), [`internal/app/production_workflow.go`](../internal/app/production_workflow.go), [`internal/app/videoreview.go`](../internal/app/videoreview.go), [`internal/app/spend.go`](../internal/app/spend.go), [`internal/app/checks.go`](../internal/app/checks.go).

Общие модули `frontend/src/shared`: [`frontend/src/shared/production-workflow.ts`](../frontend/src/shared/production-workflow.ts), [`frontend/src/shared/production-labels.ts`](../frontend/src/shared/production-labels.ts), [`frontend/src/shared/generation-consent.ts`](../frontend/src/shared/generation-consent.ts), [`frontend/src/shared/video-review.ts`](../frontend/src/shared/video-review.ts).

Интерфейс вне страниц области: [`frontend/src/renderer/components/SpendChips.tsx`](../frontend/src/renderer/components/SpendChips.tsx), [`frontend/src/renderer/pages/SettingsPage/components/PurchasesSection.tsx`](../frontend/src/renderer/pages/SettingsPage/components/PurchasesSection.tsx), [`frontend/src/renderer/pages/SettingsPage/components/PurchaseDialog.tsx`](../frontend/src/renderer/pages/SettingsPage/components/PurchaseDialog.tsx), [`frontend/src/renderer/pages/SettingsPage/usePurchases.ts`](../frontend/src/renderer/pages/SettingsPage/usePurchases.ts), [`frontend/src/renderer/pages/SettingsPage/purchases.ts`](../frontend/src/renderer/pages/SettingsPage/purchases.ts).

Промпты агента: [`resources/skills/ai-clip-scene`](../resources/skills/ai-clip-scene), [`resources/skills/ai-clip-video-review`](../resources/skills/ai-clip-video-review).

## Аниматик и монтаж

Документы: [docs/montage.md](montage.md), [docs/effects.md](effects.md), [resources/templates/project/plan/animatic/README.md](../resources/templates/project/plan/animatic/README.md).

| Пакет | Назначение |
| --- | --- |
| [`internal/animatic`](../internal/animatic) | Показывает самостоятельную монтажную пробу всех планов и проверяет её свежесть по сценарию и фактическим входам. |
| [`internal/animaticfresh`](../internal/animaticfresh) | Проверяет фактические входы аниматика без заданий и записи проекта. |
| [`internal/animaticcards`](../internal/animaticcards) | Рисует условные PNG-карточки аниматика для планов без видео. |
| [`internal/buildanimatic`](../internal/buildanimatic) | Детерминированно собирает единственный полный аниматик plan/animatic/latest (инструмент build_animatic) с кэшем проверенных фрагментов и рабочий просмотр подряд идущих планов под участок песни, который latest не меняет (BuildFragment). |
| [`internal/buildreview`](../internal/buildreview) | Собирает временную видеопробу стыков из соседних сцен (инструмент build_review). |
| [`internal/montage`](../internal/montage) | Ведёт ручной монтаж соседних сцен: каталог монтажа (ViewProject), черновики plan/montage/<uuid>.json (Load/Save), экспорт пробы заданием build_review (Export), применение к сценам заданием apply_montage (Apply), путь и копия готовой пробы (VideoPath/CopyVideo) и восстановление прерванной публикации журнала plan/montage-history без инструмента (RecoverApplications/RecoverProjects). |
| [`internal/applymontage`](../internal/applymontage) | Применяет ручной монтаж (MontageDraft) к принятым комплектам assets/shots одной транзакцией (инструмент apply_montage). |
| [`internal/derivedshot`](../internal/derivedshot) | Определяет производный план по сценарию: план, материал которого собирается из принятого видео другого плана (derived_from.shot). |
| [`internal/derivedworkflow`](../internal/derivedworkflow) | Ведёт локальную сборку производного плана для его панели на странице «Производство». |
| [`internal/deriveshot`](../internal/deriveshot) | Локально собирает производный план из принятого клипа другого плана без платной генерации и принимает показанные байты (инструмент derive_shot). |
| [`internal/exportbundle`](../internal/exportbundle) | Собирает пакет для монтажёра из сценария, манифестов комплектов и разметки песни (инструмент export_edit_bundle). |
| [`internal/builtoutput`](../internal/builtoutput) | Задаёт границы удаления готовых результатов: удалять можно только обычные папки и файлы в plan/batches выбранного проекта. |
| [`internal/effects`](../internal/effects) | Библиотека локальных эффектов кадра: сборка плана из опор-состояний, эффекты поверх кадров (свет, зерно, цифровой наезд) и реверс — перестановка кадров принятого видео. |
| [`internal/shoteffects`](../internal/shoteffects) | Эффекты поверх принятого плана (свет, зерно, наезд и реверс из internal/effects): рецепт и производный ролик плана рядом с комплектом и единственная точка выбора видео плана для монтажа. |

| Страница | Назначение |
| --- | --- |
| [`AnimaticPage`](../frontend/src/renderer/pages/AnimaticPage/AnimaticPage.tsx) | Страница аниматика объединяет сборку и самостоятельный просмотр всех планов. |
| [`MontagePage`](../frontend/src/renderer/pages/MontagePage/MontagePage.tsx) | Монтаж: ручная проба из принятых планов, её черновики, экспорт и применение к сценам. |
| [`MontagePlayerPage`](../frontend/src/renderer/pages/MontagePlayerPage/MontagePlayerPage.tsx) | Отдельное окно воспроизводит несохранённый монтаж из основного окна, не создавая второй черновик. |
| [`EffectsPage`](../frontend/src/renderer/pages/EffectsPage/EffectsPage.tsx) | Страница «Эффекты» раскладкой как у «Монтажа пробы»: выбранный принятый план занимает экран — закреплённая панель с превью кадра «до» и «после» (или ролика), общей шкалой плана и действиями, под ней цепочка эффектов (свет, зерно, наезд, реверс) с параметрами. |

Сервисы и окна в `internal/app`: [`internal/app/animatic.go`](../internal/app/animatic.go), [`internal/app/montage.go`](../internal/app/montage.go), [`internal/app/montage_window.go`](../internal/app/montage_window.go), [`internal/app/derived.go`](../internal/app/derived.go), [`internal/app/effects.go`](../internal/app/effects.go).

Общие модули `frontend/src/shared`: [`frontend/src/shared/montage.ts`](../frontend/src/shared/montage.ts), [`frontend/src/shared/montage-window.ts`](../frontend/src/shared/montage-window.ts), [`frontend/src/shared/derived-shot.ts`](../frontend/src/shared/derived-shot.ts), [`frontend/src/shared/effects.ts`](../frontend/src/shared/effects.ts).

Интерфейс вне страниц области: [`frontend/src/renderer/pages/ProductionPage/components/DerivedShotPanel.tsx`](../frontend/src/renderer/pages/ProductionPage/components/DerivedShotPanel.tsx), [`frontend/src/renderer/pages/ProductionPage/components/DerivedShotPreview.tsx`](../frontend/src/renderer/pages/ProductionPage/components/DerivedShotPreview.tsx), [`frontend/src/renderer/pages/ProductionPage/components/DerivedRecipeFields.tsx`](../frontend/src/renderer/pages/ProductionPage/components/DerivedRecipeFields.tsx), [`frontend/src/renderer/pages/ProductionPage/components/DerivedShotNotice.tsx`](../frontend/src/renderer/pages/ProductionPage/components/DerivedShotNotice.tsx), [`frontend/src/renderer/pages/ProductionPage/useDerivedShot.ts`](../frontend/src/renderer/pages/ProductionPage/useDerivedShot.ts), [`frontend/src/renderer/pages/ProductionPage/derivedRecipeForm.ts`](../frontend/src/renderer/pages/ProductionPage/derivedRecipeForm.ts), [`frontend/src/renderer/pages/ProductionPage/components/FragmentPreviewDialog.tsx`](../frontend/src/renderer/pages/ProductionPage/components/FragmentPreviewDialog.tsx), [`frontend/src/renderer/pages/ProjectPage/components/EditBundleCard.tsx`](../frontend/src/renderer/pages/ProjectPage/components/EditBundleCard.tsx).

## Агенты и провайдеры медиа

Документы: [docs/agents.md](agents.md), [docs/agent-image-limits.md](agent-image-limits.md), [docs/development.md#агенты-и-провайдеры-медиа](development.md#агенты-и-провайдеры-медиа), [resources/providers/README.md](../resources/providers/README.md), [resources/skills/README.md](../resources/skills/README.md).

| Пакет | Назначение |
| --- | --- |
| [`internal/agents`](../internal/agents) | Ведёт внешних текстовых агентов SongFrame (Codex и Claude Code): реестр исполнителей, глобальный выбор агента в settings.json, диагностику программы (поиск, версия, вход), сведения аккаунта и каталог моделей, аргументы и потоковые протоколы обоих CLI, задания с историей, отменой дерева процессов и вложениями изображений, а также явный выбор исполнителей ИИ (ai.access). |
| [`internal/promptlog`](../internal/promptlog) | Ведёт журнал отправок проекта plan/prompt-log: что приложение отправило агенту или платному сервису генерации и что получило в ответ, включая ошибки, отмену и прерывание. |
| [`internal/providers`](../internal/providers) | Слой провайдеров медиа приложения: адаптеры, каталог моделей, вход и строки страницы «Среда». |
| [`internal/providers/agentexec`](../internal/providers/agentexec) | Задаёт контракты исполнителей провайдера-агента — опор (Executor, Images) и изображений референса проекта (CoverRunner); провайдер-агент — тот, чью генерацию исполняет программа-агент из реестра (MediaProviderInfo.executor). |
| [`internal/providers/codex`](../internal/providers/codex) | Адаптер провайдера изображений Codex: опоры и референсы проекта рисует программа-агент из реестра (internal/agents), отдельной программы провайдера нет. |
| [`internal/providers/kling`](../internal/providers/kling) | Адаптер провайдера генерации изображений и видео Kling: правила и проверка запроса (включая правку готового видео), каталог возможностей моделей, оценка цены, остаток кредитов и вход, строка страницы «Среда», сохранённые образы (элементы библиотеки аккаунта), отправка, опрос задания и скачивание оригинала через MCP-клиент internal/providers/kling/mcp. |
| [`internal/providers/kling/mcp`](../internal/providers/kling/mcp) | Клиент MCP-сервера Kling на стандартной библиотеке Go: вход OAuth, хранение и обновление токенов, вызовы инструментов и загрузка файлов. |
| [`internal/providers/kling/cmd/klingprobe`](../internal/providers/kling/cmd/klingprobe) | Klingprobe — инструмент разработчика для проб сервиса генерации вне производства приложения: объявления моделей, остаток кредитов, загрузка файлов, отправка одного запроса по файлу пробы (видео или изображение), ожидание результата со скачиванием и лист сравнения картинок. |
| [`internal/mediaproviders`](../internal/mediaproviders) | Go-часть реестра провайдеров медиа (frontend/src/shared/media-providers.ts). |
| [`internal/mediaadapters`](../internal/mediaadapters) | Ведёт таблицу адаптеров провайдеров генерации: id провайдера → адаптер. |
| [`internal/mediaapi`](../internal/mediaapi) | Контракт адаптера провайдера генерации: необязательные возможности, их результаты и ошибки отправки. |
| [`internal/mediarequest`](../internal/mediarequest) | Ведёт жизненный цикл одной попытки генерации у выбранного провайдера (возможности, подготовка, единственная отправка, получение оригиналов, ручной результат — при неизвестном исходе и видео ручной генерации вне приложения) и инструмент media_request. |
| [`internal/mediatest`](../internal/mediatest) | Тестовый провайдер генерации `test` без сети и платных запросов. |
| [`internal/mediatest/scenario`](../internal/mediatest/scenario) | Проигрывает сценарии эталонов платной попытки (домены media-request и cost-check в testdata/golden) и сравнивает каждый шаг с эталоном. |
| [`internal/mediafile`](../internal/mediafile) | Проверяет файлы медиа — формат и размеры изображения и расположение файла внутри своей папки — и готовит уменьшенные JPEG-копии изображений для вложений агенту (ShrinkJPEG). |
| [`internal/savedlooks`](../internal/savedlooks) | Хранит привязки «референс → сохранённый образ провайдера», считает их статусы, разбирает метки [@код] сущностей в видеопромпте (marks.go) и сверяет образы замороженного запроса перед платной отправкой (verify.go). |

| Страница | Назначение |
| --- | --- |
| [`SettingsPage`](../frontend/src/renderer/pages/SettingsPage/SettingsPage.tsx) | Настройки приложения: агент (выбор, модель, проверка программы и аккаунт), покупки у сервисов генерации для пересчёта расхода, переход к компонентам и обновление приложения. |
| [`EnvironmentPage`](../frontend/src/renderer/pages/EnvironmentPage/EnvironmentPage.tsx) | Проверка среды: что найдено, чего не хватает и для чего это нужно, вход к платным провайдерам медиа и остаток их кредитов; встроенные ресурсы приложения. |
| [`PromptLogPage`](../frontend/src/renderer/pages/PromptLogPage/PromptLogPage.tsx) | «Отправки»: что приложение отправило агенту и сервисам генерации в этом проекте и что получило в ответ, включая ошибки, остановленные и прерванные отправки. |

Сервисы и окна в `internal/app`: [`internal/app/agents.go`](../internal/app/agents.go), [`internal/app/providers.go`](../internal/app/providers.go), [`internal/app/promptlog.go`](../internal/app/promptlog.go), [`internal/app/saved_looks.go`](../internal/app/saved_looks.go).

Общие модули `frontend/src/shared`: [`frontend/src/shared/agent-providers.ts`](../frontend/src/shared/agent-providers.ts), [`frontend/src/shared/agents.ts`](../frontend/src/shared/agents.ts), [`frontend/src/shared/ai-access.ts`](../frontend/src/shared/ai-access.ts), [`frontend/src/shared/media-providers.ts`](../frontend/src/shared/media-providers.ts), [`frontend/src/shared/generation-settings.ts`](../frontend/src/shared/generation-settings.ts), [`frontend/src/shared/resolution.ts`](../frontend/src/shared/resolution.ts), [`frontend/src/shared/saved-looks.ts`](../frontend/src/shared/saved-looks.ts).

Интерфейс вне страниц области: [`frontend/src/renderer/components/AgentButton.tsx`](../frontend/src/renderer/components/AgentButton.tsx), [`frontend/src/renderer/components/AgentIcon.tsx`](../frontend/src/renderer/components/AgentIcon.tsx), [`frontend/src/renderer/components/AgentJobCard.tsx`](../frontend/src/renderer/components/AgentJobCard.tsx), [`frontend/src/renderer/components/AgentRetryDialog.tsx`](../frontend/src/renderer/components/AgentRetryDialog.tsx), [`frontend/src/renderer/components/AiButton.tsx`](../frontend/src/renderer/components/AiButton.tsx), [`frontend/src/renderer/components/AiProblemAlert.tsx`](../frontend/src/renderer/components/AiProblemAlert.tsx), [`frontend/src/renderer/components/SavedLookChip.tsx`](../frontend/src/renderer/components/SavedLookChip.tsx), [`frontend/src/renderer/hooks/useAgentJobs.ts`](../frontend/src/renderer/hooks/useAgentJobs.ts), [`frontend/src/renderer/hooks/agentEvents.ts`](../frontend/src/renderer/hooks/agentEvents.ts), [`frontend/src/renderer/hooks/useAiActionProblem.ts`](../frontend/src/renderer/hooks/useAiActionProblem.ts), [`frontend/src/renderer/hooks/useSavedLooks.ts`](../frontend/src/renderer/hooks/useSavedLooks.ts), [`frontend/src/renderer/assets/agents`](../frontend/src/renderer/assets/agents).

Ещё: [`resources/providers`](../resources/providers).

## Встроенные ресурсы

Документы: [resources/README.md](../resources/README.md), [resources/skills/README.md](../resources/skills/README.md), [docs/development.md#встроенные-ресурсы](development.md#встроенные-ресурсы).

| Пакет | Назначение |
| --- | --- |
| [`resources`](../resources) | Встраивает в бинарник ресурсы, которые приложение читает во время работы. |

Ещё: [`resources/skills`](../resources/skills), [`resources/fonts`](../resources/fonts).

## Инструменты комплекса, семантика форматов и эталоны

Документы: [docs/development.md#инструменты-комплекса](development.md#инструменты-комплекса), [docs/development.md#тестовые-данные](development.md#тестовые-данные), [testdata/golden/README.md](../testdata/golden/README.md), [testdata/README.md](../testdata/README.md).

| Пакет | Назначение |
| --- | --- |
| [`internal/tools`](../internal/tools) | Запускает инструменты комплекса по имени на папке проекта (метод контракта tools.run(project, name, args) → ToolResult). |
| [`internal/toolrt`](../internal/toolrt) | Модель значений инструментов комплекса, в которой зафиксированы их файлы и вывод: строгий разбор и запись JSON, текстовые записи значений (repr для сообщений, str для текста), равенство и истинность, индексация, приведение и округление чисел, десятичная арифметика, чтение и атомарная запись JSON, операции над путями и разбор аргументов командной строки. |
| [`internal/toolregex`](../internal/toolregex) | Регулярные выражения с поиском с возвратом и классами Unicode для шаблонов инструментов (lint_registry, shot_status, check_workspace и др.). |
| [`internal/toolsubcmd`](../internal/toolsubcmd) | Разбор аргументов с обязательной подкомандой для CLI платной попытки (prog media_request, cost_check): у подкоманд — логические флаги, опции с одним или несколькими значениями, обязательные опции, списки допустимых значений, дробные значения и одна взаимоисключающая группа (в том числе обязательная). |
| [`internal/toolcli`](../internal/toolcli) | Общий каркас CLI-инструментов: результат запуска (код, stdout, stderr), печать строк со строгим кодированием UTF-8, завершение ошибкой аргументов, сообщением или необработанной ошибкой. |
| [`internal/dynvalue`](../internal/dynvalue) | Динамическая модель значений проектных JSON-файлов и ответов приложения: документ читается без схемы, а доменный код работает с деревом значений по фиксированным правилам истинности, строгого равенства, текстового приведения, порядка свойств и записи JSON. |
| [`internal/golden`](../internal/golden) | Загружает эталоны поведения testdata/golden, собирает из них входные мини-проекты и сравнивает с эталонами результаты. |
| [`internal/texttest`](../internal/texttest) | Сверяет сообщения Go с ключами и подстановками словарей TypeScript в тестах. |

Сервисы и окна в `internal/app`: [`internal/app/tools.go`](../internal/app/tools.go).

Ещё: [`testdata`](../testdata).

## Сборка, проверки репозитория и поставки

Документы: [docs/development.md#команды](development.md#команды), [docs/development.md#поставки](development.md#поставки), [AGENTS.md#документация-и-код](../AGENTS.md#документация-и-код), [packaging/README.md](../packaging/README.md), [packaging/windows/README.md](../packaging/windows/README.md), [dev-skills/songframe-build/SKILL.md](../dev-skills/songframe-build/SKILL.md), [dev-skills/songframe-release/SKILL.md](../dev-skills/songframe-release/SKILL.md).

| Пакет | Назначение |
| --- | --- |
| [`scripts/packtool`](../scripts/packtool) | Packtool — инструмент сборщика поставок и проверок разработчика: лицензионные материалы, квитанции сборки, значки темы hicolor, политика runtime AppDir, подготовка и статическая проверка Windows-поставки, проверка рецептов на паре FFmpeg/ffprobe и синтетические медиафикстуры. |
| [`scripts/appimage-bootstrap`](../scripts/appimage-bootstrap) | Стартовый помощник AppImage, который AppRun запускает до GTK/WebKit: проверяет, может ли bubblewrap песочницы WebKit создать user namespace, и при запрете с согласия пользователя ставит профиль AppArmor на путь этого AppImage (--setup-apparmor выполняет только настройку). |
| [`internal/repodocs`](../internal/repodocs) | Проверяет, что документация репозитория не разошлась с кодом, и генерирует карту кода docs/code-map.md. |

Ещё: [`Taskfile.yml`](../Taskfile.yml), [`.github`](../.github), [`scripts`](../scripts), [`packaging`](../packaging), [`www`](../www), [`component_smoke.go`](../component_smoke.go), [`update_smoke.go`](../update_smoke.go), [`resources/icon.png`](../resources/icon.png), [`resources/icon.ico`](../resources/icon.ico).
