# Поставки

Сборка выполняется только в этом репозитории, соседние каталоги ей не нужны. Codex находит [скилл сборки](../dev-skills/songframe-build/SKILL.md) по относительной ссылке в `.agents/skills/`.

Linux AppImage и deb-пакет описаны ниже; для Windows amd64 NSIS использовать [отдельный рецепт](windows/README.md) и `wails3 task package:windows`. macOS не поддерживается.

Версия поставки находится в [VERSION](VERSION) и вшивается в бинарник (`internal/appversion`): по ней обновление из приложения сравнивает выпуски. Выпуск требует версии `X.Y.Z` без суффикса. Commit, push и публикация в эту процедуру не входят.

## Состав и проверяемая платформа

Первая база — **Ubuntu 24.04 amd64, glibc 2.39**. Сборочная и доступная настольная машина — Ubuntu 24.04; изолированная проверка использует Ubuntu 24.04 Docker. Более старые glibc и другие дистрибутивы пока не приняты. Для Windows и macOS рецепт этого пакета не применяется.

AppImage содержит production Go-бинарник со встроенным frontend, GTK4, WebKitGTK 6.0 с helper processes, их библиотеки/ресурсы, bootstrap AppArmor и лицензионные материалы. GStreamer не вкладывается: ядро, plugins-base и плагины берутся из одной системной установки. Вложенная `libgstreamer` искала бы плагины рядом с собой внутри образа, не нашла бы `appsink`/`autoaudiosink`, и процесс страницы WebKit падал бы при первом `<audio>`. Собственных Node и Git нет. FFmpeg/ffprobe, ORT и модели находятся вне AppImage и устанавливаются пользователем через «Инструменты» → «Компоненты». Приложение использует app ID `tools.songframe.desktop` и профиль `songframe-desktop`; smoke использует новые временные профили.

Системе нужны графическая сессия X11/Wayland, драйверы Mesa/GL/EGL/GBM, ALSA/PulseAudio, D-Bus, fonts/fontconfig, CA certificates, `bubblewrap`, `xdg-dbus-proxy`, GStreamer с GL-библиотекой и plugins. На Ubuntu базовый runtime устанавливается средствами ОС:

```sh
sudo apt install ca-certificates bubblewrap xdg-dbus-proxy \
  libgl1 libegl1 libgles2 libgl1-mesa-dri libgbm1 libasound2t64 fonts-dejavu-core \
  libgstreamer-gl1.0-0 gstreamer1.0-plugins-base gstreamer1.0-plugins-good gstreamer1.0-libav
```

AppImage не обещает встроить драйверы GPU и все кодеки внешнего медиа. Отсутствие библиотек старта исправляется до открытия приложения, а не экраном компонентов. Проверка WebView-медиа выполняется отдельно от FFmpeg/ORT.

Рецепт упаковки использует закреплённый Wails **3.0.0** и linuxdeploy с проверкой SHA-256 в [package-linux.sh](../scripts/package-linux.sh). Ресурсы WebKit перемещает штатный Wails generator; его рабочий каталог `usr/lib` сохраняется. [Руководство Wails](https://wails.io/guides/build/linux/) описывает этот способ сохранения песочницы.

## Команды сборки

Нужны Go 1.26+, C-компилятор, Wails CLI 3.0.0, Node/Yarn проекта, GTK4/WebKitGTK 6.0 development packages, `curl`, `file`, `pkg-config`, `dpkg-query` и `readelf`. Лицензии, квитанции и политику runtime готовит Go-инструмент [packtool](../scripts/packtool/main.go) (`go run ./scripts/packtool`); в поставку он не входит. В чистом checkout сначала `wails3 task deps`.

```sh
wails3 task check
wails3 task package:linux
```

`package:linux` заново генерирует bindings, проверяет TypeScript, собирает frontend и Go, упаковывает системные библиотеки через Wails, добавляет bootstrap, лицензии и значок в теме hicolor образа, финализирует AppImage. В GTK4 значок окна задаётся только именем из темы: приложение при старте назначает окнам значок `songframe`, и AppImage находит его в своей теме (созданный Wails `AppRun.wails`, которому передаёт управление [AppRun](linux/AppRun), добавляет `$APPDIR/usr/share` в `XDG_DATA_DIRS`), поэтому док показывает значок и без интеграции AppImage в систему; deb — из системной темы. Финализация использует appimagetool из того же закреплённого linuxdeploy и runtime уже созданного Wails-образа; повторного обхода всех системных библиотек нет. Артефакты в `build/release`:

- `songframe-<VERSION>-linux-x86_64.AppImage`;
- рядом `<имя>.sha256` и `<имя>.build.json`: версия, исходный commit и dirty, SHA/размер, распакованный объём, минимум ОС и версия упаковщика.

AppImage оставлять в штатной папке. Повторная локальная сборка той же версии заменяет её предыдущий локальный результат; отчёты проверок создавать в новой папке. Это не рецепт переиздания опубликованных релизов. Состав лицензий собирает подкоманда `notices` инструмента [packtool](../scripts/packtool/notices.go): материалы system/Go/frontend и MIT notice Forktopus. Сетевые компоненты и их собственные notices устанавливаются отдельным менеджером.

В перечень системных пакетов входят владельцы реально вложенных ELF под `usr/lib`, включая помощники WebKit. Поиск сверяет GNU Build ID, который сохраняется при размещении библиотек, либо полное содержимое ELF без Build ID. Для скопированного файла, который в системе был ссылкой, берётся пакет, владеющий файлом её цели. Если происхождение ELF нельзя подтвердить или у найденного пакета отсутствует copyright, сборка прерывается.

После обработки AppDir packtool заменяет своё дерево уведомлений и удаляет автоматические копии copyright linuxdeploy для удалённых библиотек, если их пакеты больше не поставляют ELF или другие файлы. GTK-плагин также копирует схемы GSettings и typelibs. При очистке copyright packtool учитывает такие ресурсы, а перечень пакетов описывает вложенные ELF. Команда `go test ./scripts/packtool -run TestSystemPackagesIdentifyDeployedELFs` проверяет происхождение файлов на [синтетических ELF](../scripts/packtool/notices_test.go).

В лицензиях всех поставок материалы frontend-зависимости лежат в `frontend/<name>/<version>`. Если при обходе обнаруживается ещё один исходный каталог той же версии, его метаданные и уведомления сохраняются отдельно в подкаталоге `copies` под порядковым номером.

## Обычная локальная проверка

Сначала проверить конечный файл на хосте:

```sh
wails3 task smoke:host APPIMAGE=/absolute/file.AppImage OUTPUT=/tmp/new-host-check
```

Сценарий запускает конечный AppImage через пользовательский systemd manager, как обычная desktop-сессия: без разрешающего профиля агента и без `--appimage-extract-and-run`. Используются новый профиль и отдельные XDG config/cache/data, сохраняются `startup.json` и журнал. Проверяются также FUSE и штатная подготовка AppArmor; при первом запуске пользователь подтверждает системный диалог настройки. Если задача — получить локальную сборку для ручной проверки, начинать с него. Он подтверждает запуск на текущем хосте; переносимость и отсутствие скрытых системных зависимостей проверяются отдельно, когда это нужно задаче.

## Дополнительная проверка чистой системы

```sh
wails3 task smoke:appimage \
  APPIMAGE=/absolute/build/release/songframe-<VERSION>-linux-x86_64.AppImage \
  OUTPUT=/tmp/songframe-appimage-new-check
```

Сценарий [smoke-appimage.sh](../scripts/smoke-appimage.sh) собирает окружение из [smoke.Dockerfile](linux/smoke.Dockerfile), затем запускает конечный файл непривилегированным пользователем, без сети и без системных GTK/WebKit, Node, Go, Git, FFmpeg и ffprobe, с пустым профилем компонентов. Новый профиль и `startup.json` сохраняются в выбранной папке. Успех — настоящий React frontend вызвал Wails State и подтвердил монтирование страницы. Сборка образа может требовать сеть; само приложение проверяется offline.

В Docker разрешены user namespaces и mount `/proc` внутренней sandbox через container security options (`seccomp`/`systempaths`), иначе внешние seccomp/AppArmor блокируют внутреннюю песочницу. Песочница WebKit остаётся включённой; эта проверка не подтверждает desktop AppArmor setup или FUSE mount. Если Ubuntu запрещает uid mapping даже для container unconfined, можно задать `SONGFRAME_SMOKE_APPARMOR_PROFILE` с именем уже установленного профиля, разрешающего userns. В среде агента проверен существующий профиль `chatgpt`; сценарий не создаёт и не изменяет политику хоста. Это свойство тестовой среды, а не зависимость распространяемого приложения. При read-only Docker config можно задать отдельный `DOCKER_CONFIG=/tmp/songframe-docker-config`; Go cache аналогично задаётся через `GOCACHE`.

В среде без FUSE используется `--appimage-extract-and-run`; ручное извлечение описано в [документации AppImage](https://docs.appimage.org/user-guide/run-appimages.html). Обычный desktop mount проверяется отдельно, если доступен `/dev/fuse`.

## AppArmor до WebKit

[Bootstrap](../scripts/appimage-bootstrap/main_linux.go) и [AppRun](linux/AppRun) адаптированы из [Forktopus](https://github.com/forktopus/forktopus/blob/main/scripts/appimage/main_linux.go), MIT notice сохранено. На Ubuntu с ограниченными user namespaces bootstrap проверяет **реальный bubblewrap** до GTK. Проверка Go Cloneflags с uid_map, записываемым родительским процессом, недостаточна: она может пройти, когда самому bwrap AppArmor уже запрещает uid mapping. Если требуется настройка, системный `zenity` запрашивает согласие, затем `pkexec` — пароль. Профиль разрешает userns только точному пути исходного AppImage. После настройки выполняется повторный запуск от обычного пользователя; перемещение файла может требовать новой настройки. Явная команда — `./file.AppImage --setup-apparmor`. Не выключать WebKit sandbox, глобальный AppArmor или sysctl ради запуска. Отмена завершает запуск без изменения политики.

Компонентный CLI smoke и `--help` не создают WebView и не требуют этой подготовки. GUI `--smoke` использует обычную песочницу. Автоматические тесты bootstrap подменяют `pkexec`/`zenity`; они не меняют конфигурацию машины.

## Запуск из терминала VS Code в snap

Если из обычного терминала окно работает, а из встроенного терминала VS Code обрываются загрузки медиа и вызовы Go с `WebLoaderStrategy::internallyFailedLoadTimerFired`, проверьте окружение запуска. Здесь через snap установлен сам VS Code. Его пути к модулям GIO могут попасть в WebKitGTK. При загрузке TLS-модуля из snap с несовместимой `libpthread` из core20 падает сетевой процесс WebView.

В [точке входа](../docs/development.md#точка-входа) SongFrame восстанавливает окружение своего процесса, которое затем наследуют внешние программы. [snapOriginals и restoreSnapEnvironment](../snap_environment.go) используют все записи с непустым именем перед суффиксом `_VSCODE_SNAP_ORIG`:

- `XDG_DATA_DIRS_VSCODE_SNAP_ORIG` с непустым значением возвращает прежний список каталогов в `XDG_DATA_DIRS`.
- Пустая `GIO_MODULE_DIR_VSCODE_SNAP_ORIG` означает, что исходной переменной не было. SongFrame удаляет `GIO_MODULE_DIR`.
- Без таких записей окружение остаётся прежним. Настройки родительского терминала и политика AppArmor не меняются.

[Тесты восстановления](../snap_environment_test.go) проверяют отбор имён, возврат значения и удаление переменной. Из корня выполните `go test . -run '^(TestSnapOriginals|TestRestoreSnapEnvironment)$'` (в чистом дереве сначала [подготовьте bindings](../docs/development.md#как-проверять)). Эти тесты подставляют переменные окружения. Загрузку окна проверяют отдельно по [инструкции для WebView](../docs/development.md#нативные-проверки-окна).

## Установка компонентов и реальный CPU inference

Создать новый JSON-запрос с абсолютными путями четырёх **внешних** закреплённых файлов. Профиль должен ещё не существовать, его родитель должен существовать:

```json
{
  "profileDirectory": "/tmp/songframe-component-new-profile",
  "localFiles": {
    "ffmpeg": "/absolute/ffmpeg-linux.tar.xz",
    "ort-cpu": "/absolute/onnxruntime-linux-x64.tgz",
    "ctc-ru": "/absolute/alignment.onnx",
    "ctc-vocab": "/absolute/vocab.json"
  }
}
```

```sh
/absolute/file.AppImage --appimage-extract-and-run \
  --component-smoke-input /absolute/request.json \
  --component-smoke-report /absolute/result.json \
  --smoke-timeout 10m
```

Режим использует тот же `Manager.Install` и `Manager.Check`, что приложение. Четыре LocalFiles исключают сетевую загрузку; PATH отключён внутри проверочного менеджера. Вместо FFmpeg-архива разрешён абсолютный путь готовой программы `ffmpeg` с соседним `ffprobe`: менеджер подключает пригодную пару по месту и не распаковывает большой XZ повторно. ORT, CTC и словарь в обоих режимах действительно устанавливаются в новый профиль. Успешная установка проверяет SHA, staging, публикацию поколений и файлы. Далее проверяются FFmpeg recipes, загрузка отдельной ORT library/API 27, CPU provider и реальная CTC session. Секунда синтетического сигнала 16 kHz должна дать finite logits `[1,49,39]`. Изменения ML-рецепта, настоящие клипы и ручная разметка не нужны.

Код 0 и `status: ready` в отчёте означают готовность `ctc-existing-vocals`. Ошибки отдельных моделей проверяются по snapshot, а не только по возврату Check. Это короткий inference, не полный CTC workflow и не оценка качества трека. Профиль после проверки остаётся для осмотра; пользовательские профили не читаются. По умолчанию timeout 30s, для импорта большого XZ задавать явно 10m или больше; CreateSession учитывает отмену после возврата native-вызова.

## deb-пакет

```sh
wails3 task package:deb
wails3 task smoke:deb DEB=/absolute/build/release/songframe-<VERSION>-linux-amd64.deb OUTPUT=/tmp/new-deb-check
```

[package-deb.sh](../scripts/package-deb.sh) собирает тот же production-бинарник, что AppImage, и упаковывает его `dpkg-deb` в `songframe-<VERSION>-linux-amd64.deb` (версия Debian `X.Y.Z~суффикс`). В пакет входят `/usr/bin/songframe`, `songframe.desktop`, значок в теме hicolor (16–512 px, подкоманда `icons` инструмента packtool), лицензии и [профиль AppArmor](linux/deb/apparmor-songframe) `/etc/apparmor.d/songframe`. Библиотек внутри нет: GTK4, WebKitGTK 6.0, libsoup и glib определяет `dpkg-shlibdeps` по ELF, а невидимый в ELF рантайм WebKit — bubblewrap, xdg-dbus-proxy, GStreamer с плагинами, Mesa и сертификаты — перечислен в Depends явно. Рядом пишутся `.sha256` и `.build.json` с итоговыми Depends.

Профиль AppArmor разрешает user namespaces только `/usr/bin/songframe`, как профили браузеров в Ubuntu: песочница WebKit остаётся включённой, общая политика не ослабляется. При включённом AppArmor `postinst` загружает профиль при настройке пакета. Если загрузка не удалась, настройка завершается с ошибкой. После устранения причины её можно повторить командой `sudo dpkg --configure songframe`. При отключённом AppArmor настройка проходит без загрузки профиля. При удалении пакета `prerm` выгружает профиль. Отдельная настройка `--setup-apparmor`, как у AppImage, для deb не нужна.

`smoke:deb` ставит пакет `apt` в чистую Ubuntu 24.04 без Recommends и запускает GUI smoke без сети обычным пользователем: так проверяется достаточность Depends. Если хост запрещает uid mapping в контейнере, задать `SONGFRAME_SMOKE_APPARMOR_PROFILE`, как для `smoke:appimage`. Установка на настольную систему (`sudo apt install ./файл.deb`) и загрузка профиля AppArmor проверяются отдельно вручную. Пересобранный пакет той же версии `apt` молча пропускает («уже установлен пакет самой новой версии»): для проверки локальной сборки ставить его с `--reinstall`.

При двойном щелчке по локальному deb Центр приложений Ubuntu 24.04 получает описание через PackageKit. В этом сценарии кириллица может заменяться знаками вопроса, поэтому поле `Description` в [шаблоне пакета](linux/deb/control.in) заполняем по-английски символами ASCII. Проверяйте заголовок и текст карточки до установки. Команда `dpkg-deb` читает описание напрямую и не воспроизводит эту замену.

При обновлении APT может повторно использовать описание установленной версии, если у обоих пакетов отсутствует `Description-md5`. [Рецепт сборки](../scripts/package-deb.sh) вычисляет этот идентификатор по полному тексту описания. На машине с установленным SongFrame сравните заголовок и текст нового пакета в выводе `dpkg-deb -f ./пакет.deb Description` и `apt show ./пакет.deb`.

В карточке локального файла Центр приложений может показать стандартный значок, неизвестного издателя и лицензию `unknown`. Команда `dpkg-deb -f ./пакет.deb Maintainer` показывает сопровождающего пакета. В списке `dpkg-deb -c ./пакет.deb` проверьте наличие значков hicolor, файла `songframe.desktop` и файла лицензии `/usr/share/doc/songframe/copyright`.

## Обновление из приложения

Кнопка в «Настройках» читает последний выпуск `ai-animation-tools/songframe` на GitHub и выбирает вложение своей поставки: AppImage, deb или установщик Windows. Пакет скачивается в `updates/` каталога состояния, сверяется с размером и digest SHA-256 из GitHub API и сбрасывается на диск до публикации. AppImage заменяется атомарно по тому же пути после успешного сброса новой копии (профиль AppArmor привязан к пути и остаётся действительным) и перезапускается после выхода прежнего процесса. Установщик Windows запускается, и приложение закрывается. deb приложение показывает для ручной установки через `sudo apt install`. Профиль, проекты и компоненты обновление не трогает.

Проверка на хосте без GitHub — подставной выпуск 99.0.0 с копией того же AppImage:

```sh
wails3 task smoke:update APPIMAGE=/absolute/file.AppImage OUTPUT=/tmp/new-update-check
```

Сценарий запускает AppImage в отдельном scope пользовательского systemd с `--update-smoke-input`: настоящий менеджер обновления скачивает и сверяет пакет, заменяет запущенный файл и перезапускает его с GUI smoke. Успех — отчёт перезапущенной версии с `"passed": true`, файл совпадает с пакетом, не осталось `.update` и смонтированных образов. Для нового пути файла сначала нужен `smoke:host` (настройка AppArmor). Проверка в Windows — в [рецепте Windows](windows/README.md#ручная-проверка-в-vm).

При возврате в «Настройки» во время скачивания страница продолжает читать состояние менеджера обновлений. Готовность или ошибка появляются без повторного скачивания; уход со страницы прекращает только её опрос.

## Границы приёмки

Раздельно записывать build, чистый GUI startup, установку/CPU inference, WebView audio/video, desktop AppArmor/FUSE и физическое аудио. Docker не подтверждает доступ к реальной звуковой карте. Windows amd64 и WebView2/VC++ prerequisites проверяются по [рецепту Windows](windows/README.md); Linux-проверки их не подтверждают.

## Защита Linux-рецепта от второго GTK/WebKit

Применяется только при явно запрошенной Linux-сборке. Правка рецепта сама по себе не запускает сборку, распаковку или очистку существующего AppImage.

Wails 3.0.0 может захватить helpers обеих установленных WebKit ABI. Сразу после generator рецепт вызывает `go run ./scripts/packtool runtime-policy prune APPDIR`: старые GTK2/3, WebKitGTK4.x/JavaScriptCore4.x, helpers и typelibs удаляются только если остающиеся ELF их не требуют. Анализ DT_NEEDED/SONAME выполняет readelf без запуска файлов. Внешние directory symlinks не обходятся. Общие GdkPixbuf/Pango/Cairo/libsoup сохраняются. Тем же шагом удаляются вложенные `libgst*-1.0.so*`: зависимость WebKit и GTK media от них разрешается системными библиотеками и не считается нарушением.

В остающемся дереве [проверка состава](../scripts/packtool/runtimepolicy.go) требует GTK4/WebKit6 и ровно один каталог `webkitgtk-6.0`. Даже пустой второй каталог делает выбор неоднозначным. Затем проверяется, что `WebKitWebProcess` и `WebKitNetworkProcess` встречаются по одному разу и оба находятся в выбранном каталоге. При любом из этих нарушений `prune` останавливается до первого удаления.

Перед финализацией отдельный `check` без записи проверяет те же условия и блокирует попадание старого стека или копии GStreamer в образ, в том числе при замаскированных именах файлов/SONAME. При отказе финализатор не запускает исходный образ и упаковщик. Metadata повторяет проверку перед записью квитанции. Предыдущий готовый AppImage заменяется только после успешной финализации нового файла. Go module cache и системные библиотеки не изменяются.

Для [адресной проверки](../scripts/packtool/runtimepolicy_test.go) нужны gcc и readelf. Тесты создают синтетические ELF во временном каталоге и проверяют причины отказа, отчёт и сохранность дерева без пересборки приложения.

```sh
go test ./scripts/packtool -run 'Policy|Finalizer' -v
```

Тесты покрывают 10 синтетических сценариев, включая отказ финализатора до обращения к runtime/toolchain; им нужны `gcc` и `readelf`, без них тесты пропускаются.
