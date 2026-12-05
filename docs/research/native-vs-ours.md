# Родной Figma MCP и figbridge: сравнение инструментов

Состояние на 2026-11-25. Источники: [Tools and prompts](https://developers.figma.com/docs/figma-mcp-server/tools-and-prompts/), скиллы [figma/mcp-server-guide](https://github.com/figma/mcp-server-guide) (коммит `5e47908`), наш код на `0b449ea`.

## Чем различаются архитектуры

| | Родной MCP | figbridge |
|---|---|---|
| Где работает | Удалённый сервер `mcp.figma.com` (и десктопный для части read) с доступом к облачным файлам по `fileKey` | Локальный Go-сервер + плагин в открытом файле Figma Desktop, WebSocket `localhost:1994` |
| Как пишет в холст | Почти только `use_figma`: модель присылает JS, он выполняется через Plugin API с расширениями рантайма | Типизированные инструменты (`create_frame`, `set_fills`, …), по одному действию за вызов |
| Как адресует файл | `fileKey` (+ `nodeId`) в каждом вызове | Открытый в Figma файл; `fileKey` не нужен |
| Картинки | `use_figma` не умеет добавлять новые изображения; нужны `upload_assets` / `generate_image` | `import_image` (base64) — работает локально |
| Обучение модели | Скиллы (`figma-use`, `figma-generate-design`, …) — тысячи строк правил под `use_figma` | MCP prompts (`design_strategy` и др.) — общие советы без auto-layout sizing и компонентов |

Главный вывод: скиллы Figma написаны под `use_figma` и под API, которого нет в публичном Plugin API (см. [use-figma-runtime.md](use-figma-runtime.md)). Наши типизированные инструменты не могут выразить то, чему эти скиллы учат: FILL/HUG, перенос текста по ширине, компоненты и инстансы, перенос узла к другому родителю.

## Read

| Родной | Параметры / ответ | Наш аналог | Расхождение | Решение |
|---|---|---|---|---|
| `get_metadata` | `fileKey`, `nodeId`; XML-структура поддерева (id, name, type, x, y, width, height); без `nodeId` — страницы файла | `get_metadata` | Наш без параметров отдаёт имя файла, список страниц, текущую страницу. Структуру поддерева отдают `get_design_context` / `get_node` в JSON | Совместимость в [2]: `nodeId` → XML; без параметров — как сейчас |
| `get_screenshot` | `fileKey`, `nodeId` (один); по умолчанию ответ — изображение по URL, base64 — только с `enableBase64Response` | `get_screenshot` | Наш принимает `nodeIds[]`, `format`, `scale`; отдаёт base64 **текстом** (дорого по токенам, модель не «видит» картинку) | Совместимость в [2]: `nodeId`, ответ — MCP image content (URL у нас неприменим — локальный сервер) |
| `get_design_context` | `fileKey`, `nodeId`, `clientFrameworks`, `clientLanguages`; ответ — код (по умолчанию React + Tailwind) + ассеты | `get_design_context` | Наш: `depth`, `detail`; дерево узлов в JSON по выделению или странице, кода нет | Совместимость в [2]: принимать `nodeId` и игнорировать `client*`; генерация кода — не нужна (задача проекта — вёрстка в Figma) |
| `get_variable_defs` | `fileKey`, `nodeId`; переменные и стили, **использованные** в выделении | `get_variable_defs` | Наш: все локальные коллекции и переменные, без привязки к узлу | Совместимость в [2]: `nodeId` → использованные в поддереве; без — как сейчас |
| `download_assets` | до 20 узлов, PNG/JPG/SVG/PDF, `defaultScale` 0.01–4, исходные изображения | `save_screenshots` | Близко по смыслу: наш пишет экспорт в файлы на диске | Не нужно (наш покрывает) |
| `export_video` | `fileKey`, `nodeId` или `jobId` (опрос), `fps` 5–60, `quality`, `constraint`, `ttlSeconds`; MP4 анимации фрейма, до 5 минут | — | Нет | Не нужно (облачное, анимация) |
| `get_motion_context` | `nodeId`, `recursive`; анимации, easing, CSS keyframes | — | Нет | Не нужно для вёрстки |
| `get_figjam` | XML + скриншоты FigJam | — | Плагин не работает в FigJam (`editorType: figma, dev`) | Не нужно сейчас |
| `get_comments` | фильтры по странице, автору, треду | — | Комментарии недоступны в Plugin API | Не нужно (облачное) |
| `get_libraries` | подключённые и доступные библиотеки | — | Plugin API видит только `teamLibrary` переменные | Не нужно (облачное) |
| `search_design_system` | текстовый поиск компонентов, переменных, стилей по библиотекам | `search_design_system`, `get_local_components`, `get_styles` | Совпадает по формату (`queries[]`, `includeLibraryKeys`) + шорткаты; ищет локально в файле + переменные `teamLibrary` | Реализован (локально + `teamLibrary`) |
| `get_code_connect_map` | маппинг инстансов в компоненты кода | — | Code Connect — облачный | Не нужно |
| `whoami` | email, планы, места | — | — | Не нужно (облачное) |

Наши read-инструменты без родного аналога (остаются как есть): `get_document`, `get_pages`, `get_selection`, `get_node`, `get_nodes_info`, `search_nodes`, `scan_text_nodes`, `scan_nodes_by_types`, `get_reactions`, `get_viewport`, `get_fonts`, `get_styles`, `get_local_components`, `get_annotations`, `save_screenshots`. Родные скиллы делают то же через `use_figma` с read-скриптами.

## Write

| Родной | Параметры / ответ | Наш аналог | Расхождение | Решение |
|---|---|---|---|---|
| `use_figma` | `code` (JS), `skillNames` (только логирование), `fileKey`, `sessionId`; ответ — JSON из `return` + изображения из `node.screenshot()`/`figma.io.write`; ошибка с `safeToRetryWithoutCanvasRead`; лимит запроса 100 KiB | — | Нет совсем | Совместимость в [2]: `use_figma` + полифиллы рантайма |
| `create_new_file` | новый файл в черновиках | — | Плагин работает только в открытом файле | Не нужно (облачное) |
| `upload_assets` | PNG/JPG/GIF/WebP/SVG, до 10 МБ и 60 файлов; заливкой в слой или новыми фреймами; SVG → векторы | `import_image` | Наш: один PNG/JPG base64, всегда новый прямоугольник; заливки существующего узла и SVG нет | Расширение в [3]: `nodeId` для заливки существующего узла; SVG — `figma.createNodeFromSvg` (оценить там же) |
| `generate_image`, `generate_vector_illustration` | генерация AI Figma (кредиты) | — | — | Не нужно (облачное) |
| `html_to_figma` | HTML-документ → слои (до 20 элементов) | — | — | Не нужно сейчас; идея для будущего: «вёрстка через HTML» |
| `generate_figma_design` | захват живого веб-UI в файл | — | — | Не нужно (облачное) |
| `generate_diagram` | Mermaid → FigJam | — | — | Не нужно (FigJam) |
| `send_code_to_figma`, шейдеры, генеративные плагины, Weave, Code Connect write | — | — | — | Не нужно (облачное) |

Наши write-инструменты без родного аналога (родные скиллы делают это через `use_figma`): `create_frame`, `create_rectangle`, `create_ellipse`, `create_text`, `set_text`, `set_fills`, `set_strokes`, `move_nodes`, `resize_nodes`, `rename_node`, `clone_node`, `delete_nodes`. Что им не хватает для структурной вёрстки — в [3] и [weak-model-landing-audit.md](weak-model-landing-audit.md).

## Prompts

| Родной | Наш | Решение |
|---|---|---|
| `create_design_system_rules` — генерирует файл правил «дизайн → код» | — | Не нужно (направление «дизайн → код») |
| — | `read_design_strategy`, `design_strategy`, `text_replacement_strategy`, `annotation_conversion_strategy`, `swap_overrides_instances`, `reaction_to_connector_strategy` | `design_strategy` и `read_design_strategy` заменяются скиллами в [4], остальные — пересмотреть там же |

## Ограничения, которые стоит повторить

- Запрос `use_figma` — не больше 100 KiB (UTF-8); base64 изображений в код не встраивать.
- `get_screenshot` у Figma — один узел за вызов; `node.screenshot()` по умолчанию scale 0.5 и не больше 1024 px по большей стороне.
- У нас таймаут запроса к плагину 30 с (60 с для `get_document`), у follower — HTTP 35 с: для длинных `use_figma` мало ([2]).

## Что есть у нас и нет у них

- Работа без облака, аккаунта и лимитов запросов; любой план Figma.
- Добавление изображений с диска в файл (`import_image`) — у Figma `use_figma` так не может.
- Сохранение экспорта на диск (`save_screenshots`).
- Узкие read-инструменты, которые не требуют писать JS (`scan_text_nodes`, `get_reactions`, `get_annotations` и др.).
