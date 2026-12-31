# Ресурсы оболочки

`icon.png` и `icon.ico` — значок приложения. Исходное изображение предоставлено пользователем; это его производные для приложения. Корневая лицензия MIT — в `LICENSE`.

Linux AppImage включает PNG как значок desktop entry; исходники и рецепт упаковки находятся в `packaging/`. Исходный JPEG, модели, медиа клипов и экспериментальные отчёты в поставку не копируются.

## Шаблон проекта

`templates/project/` — шаблон новой папки клипа вместе с `.gitignore`, `.gitkeep` и `.gitattributes`. `.gitattributes` направляет видео, аудио и изображения клипа в Git LFS; `internal/newproject` включает LFS в новом репозитории (`git lfs install --local`), если Git LFS установлен. В самом репозитории SongFrame этот файл действует только на папку шаблона, поэтому медиа в шаблон не кладут. Правки шаблона вносятся только здесь и вместе с эталонами `testdata/golden/project-create`: шаблон меняет результат программы.

Шаблон встраивается в бинарник (`resources.go`, `//go:embed all:templates/project`; префикс `all:` нужен для скрытых файлов) и доступен через `resources.ProjectTemplate()` как `fs.FS` с корнем шаблона. Копирует его с подстановкой `{{project_name}}`, `{{animatic_video}}` и `{{fps}}` (частота кадров числом) пакет `internal/newproject`; плейсхолдеры подставляются только в текстовые файлы (`.md`, `.json`, `.txt`, `.yml`, `.yaml`, `.gitignore`, `.gitkeep`). В JSON строковые значения экранируются, включая кавычки, обратные косые черты и управляющие символы; остальные текстовые файлы получают обычные значения. Перед переносом временной папки на выбранный путь готовый `plan/project.json` проверяется тем же читателем, что при открытии проекта: при отказе временная папка удаляется, выбранный путь остаётся свободным.

## Шрифты карточек аниматика

`fonts/DejaVuSans.ttf`, `fonts/DejaVuSans-Bold.ttf` и `fonts/LICENSE` — DejaVu fonts 2.37 из пакета Debian `fonts-dejavu-core` 2.37-8; условия распространения — в `fonts/LICENSE`. Шрифты встраиваются в бинарник (`resources.go`, `//go:embed fonts`) и доступны через `resources.Font(name)`; их читает рендер карточек `internal/animaticcards`. Системные шрифты ОС не используются: переносы строк и выбор кегля карточки зависят от метрик именно этих файлов. Контрольные SHA-256 проверяет `resources_test.go`; замена шрифта меняет раскладку карточек и эталон `testdata/golden/animatic-cards`.

## Промпты агента

`skills/` — тексты промптов, которые приложение вкладывает в задания агента в режиме предложения: `ai-clip-scenario`, `ai-clip-scenario-check`, `ai-clip-reference-advice`, `ai-clip-scene` с `references/`, `ai-clip-video-review`, и сводка `README.md`. Каталог встраивается в бинарник (`resources.go`, `//go:embed skills`); `resources.Skill(name)` возвращает `skills/<name>/SKILL.md`. Для трёх шагов `resources.SkillFile` читает [story.md](skills/ai-clip-scenario/story.md), [cast.md](skills/ai-clip-scenario/cast.md) и [plans.md](skills/ai-clip-scenario/plans.md). [Планы по сюжету](../internal/scenarioworkflow/plan_task.go) также используют общие правила нарезки и состояний. Для проходов по разметке без сюжета `internal/scenarioworkflow` собирает промпт задания из `ai-clip-scenario` и правил режима предложения: байты промпта сверяют эталоны `testdata/golden/scenario-workflow/prompt-*.txt`, контрольную SHA-256 каталога проверяет `resources_test.go`. Правка текста скилла меняет промпт агента — только по решению пользователя, вместе с эталоном.

## Документы провайдеров медиа

`providers/` — документы провайдеров медиа, по одному на вид медиа и провайдера (`image/codex.md`, `image/kling.md`, `video/kling.md`, `video/manual.md` — способ видео без сервиса), и сводка `README.md`. Каталог встраивается в бинарник (`resources.go`, `//go:embed providers`); `resources.ProviderDoc(kind, id)` возвращает `providers/<вид>/<id>.md`. Для способа «По листу» приложение берёт отдельные указания провайдера видео. [Выбор раздела](providers/README.md#контракт) определяет, на какие промпты влияет правка. Документы проверяет `resources_test.go`. Добавление провайдера — документ здесь вместе со строкой реестра и папкой адаптера.
