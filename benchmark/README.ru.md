# Бенчмарк вёрстки

[English](README.md) | **Русский**

Модель верстает экран в Figma по картинке-исходнику, без подсказок о структуре. Результат оценивает `score_layout` (подкоманда `figbridge score`), процесс — по журналу агента: вызовы, ошибки, переделки, токены, время и стоимость. Рубрика — [RUBRIC.md](RUBRIC.md).

## Структура

- `config.json` — что запускать. В гит не входит; образец — [`config.example.json`](config.example.json).
- `sources/` — исходники: `catalog.png`, `dashboard.png`, `landing-bank.png`, HTML-источники `catalog.html`, `dashboard.html` и папка `coffe-html/`. В гит не входят.
- `results/` — отчёты прогонов, сводки запусков, `runs.jsonl` со всеми прогонами, `screens/` со скриншотами, `sessions/` с разбором сессий (в гит не входит) и `legacy/` со старыми результатами.
- `scripts/bench/` — харнес: `run.mjs` (запуск), `config.mjs` (конфиг и имена), `logs.mjs` (журналы), `report.mjs` (отчёт и сводка), `live.mjs` (живая строка прогресса в терминале). Тесты — `node --test scripts/bench/test/*.test.mjs`.
- `scripts/sessions/analyze-session.mjs` — разбор сессий Claude Code и OpenCode (отчёт, `--json`, `--dump`). Тесты — `node --test scripts/sessions/test/*.test.mjs`.

## Эталоны

| Эталон | Размер | Шрифт | Что проверяет |
|---|---|---|---|
| [`landing-bank.png`](sources/landing-bank.png) | 1280×4880 | гротеск (в оригинале не Inter) | Длинная страница из 6 секций: абзацы с переносом, текст в два цвета, кнопки, нумерованный список с разделителями, растровые фото рядом с UI-элементами (банковские карты в герое — UI, а не фото), промо-блок с двумя одинаковыми показателями |
| [`catalog.png`](sources/catalog.png) | 1280×1316 | Arial | Компонентизация: 8 карточек товара одной структуры (картинка, необязательный бейдж скидки, название в 1–2 строки, рейтинг, цена и необязательная старая цена, кнопка), группы чекбоксов, пагинация. Иконки — SVG |
| [`dashboard.png`](sources/dashboard.png) | 1440×1158 | Segoe UI | Вложенный auto-layout и FILL: боковое меню на всю высоту с пользователем внизу, ряд из 4 KPI-карточек равной ширины, две карточки 2:1, таблица из 6 строк со статусами трёх видов, сегментированный переключатель |
| [`slides/Promo.dc.html`](sources/coffe-html/slides/Promo.dc.html) | 1920×1080 | Manrope, Cormorant Garamond (Google Fonts через `<link>`) | HTML-прогон: веб-шрифты с чужого origin (вариативный файл, начертания по весу), Reference ставит конвертер |
| [`slides/SlideGraphics.dc.html`](sources/coffe-html/slides/SlideGraphics.dc.html) | 1920×1080 | Manrope, Cormorant Garamond | HTML-прогон: Reference 1920×1080 без растяжения и обрезки |
| [`slides/SlideLogo.dc.html`](sources/coffe-html/slides/SlideLogo.dc.html) | 1920×1080 | Cormorant Garamond | HTML-прогон: крупный логотип, веб-шрифты |

Для `catalog` и `dashboard` HTML-источник лежит рядом (`sources/catalog.html`, `sources/dashboard.html`): по нему видна задуманная структура — какие элементы повторяются, что относится к одному компоненту. В прогоне по картинке модели отдаётся **только PNG**; HTML — для того, кто оценивает, и для прогона «HTML-источник» (ниже).

PNG сняты безголовым Edge (`--force-device-scale-factor=1`, ширина = ширине страницы):

```bash
msedge --headless=new --hide-scrollbars --force-device-scale-factor=1 \
  --window-size=1280,1316 --screenshot=sources/catalog.png file:///…/benchmark/sources/catalog.html
msedge --headless=new --hide-scrollbars --force-device-scale-factor=1 \
  --window-size=1440,1158 --screenshot=sources/dashboard.png file:///…/benchmark/sources/dashboard.html
```

## Запуск

Перед запуском: собран `bin/figbridge.exe` (`npm.cmd run build:server`), в Figma открыт файл и запущен плагин figbridge, окно Figma на экране. Харнес сам проверяет сборку, ответ сервера на `/ping` и подключение плагина — при провале ничего не запускается.

```bash
npm.cmd run bench -- --dry-run              # раскрытый список прогонов, без запуска
npm.cmd run bench                          # все записи benchmark/config.json
npm.cmd run bench -- --only 2              # только запись 2
npm.cmd run bench -- --config other.json   # другой файл конфига
```

Прогоны идут строго по одному: Figma переключает текущую страницу, поэтому во время запуска не переключайте файл и не трогайте Figma. Модель создаёт страницу «Bench `<YYYY-MM-DD HH:MM>` · `<модель>` · `<effort>` · `<исходник>` · t`<порог>`» и верстает на ней; страница остаётся в файле после прогона. Промпт называет порог `score_layout`, скилл `figma-layout` берёт его из задачи.

В терминале прогон показывает живую строку `⏱ <время> · <фаза> · <действие> · <вызовы> · score <балл> < <порог>` (или `≥`) и пять шагов: Подготовка, Агент, Оценка, Отчёт, Итог. `⌛` — шаг идёт, `✅` — прошёл, `❌` — упал, `⚠️` — прошёл с оговоркой (таймаут, журнал не разобрался, порог не достигнут), `·` — не начат или пропущен. Время считается от начала текущего прогона и обновляется раз в секунду; если вывод перенаправлен в файл, строка печатается только при смене действия.

## Прогоны по исходникам (HTML, PPTX, PSD)

Рядом с прогоном по картинке поддерживаются конвертируемые исходники: в `source` указывается `.html`, `.pptx` или `.psd`/`.psb` из `sources/` или его подпапки (например, `"catalog.html"`, `"coffe-html/Nitro Coffee.html"` или `"deck.pptx"`). Харнес копирует файл — а для исходника в подпапке всю подпапку (без старых папок `*.figma/`) — в рабочую папку прогона `%TEMP%/figma-bench/<имя>/` и даёт модели запрос «Сверстай макет в Figma из файла `<file>` (лежит в текущей папке)» без прикладывания сырого бинарного/HTML-файла в контекст. Модель верстает через `html_to_tree` / `pptx_to_tree` / `psd_to_tree` → шрифты → `create_tree` с `treePath` → проверка; вывод конвертера `<name>.figma/` ложится рядом с копией исходника.

Для HTML-колод слайдов с фиксированным размером задаётся необязательное поле `viewport: "1920x1080"` — харнес добавляет размер слайда в промпт, чтобы модель передала `width`/`height` в `html_to_tree`.

Оценка читает `<name>.figma/summary.json` в рабочей папке и вызывает `bin/figbridge score --page <страница> --name <фрейм>`:

- обычная страница — экранный фрейм (по имени из сводки, мимо обёртки с `Components`) против `reference.png` конвертера;
- колода слайдов / артборды (`frameRefs`) — каждый кадр по его заголовку против своего `frames/NN-*.png`: в отчёт пишется таблица по всем кадрам, итоговый `total` прогона и строка в сводке берутся по худшему кадру;
- нет `summary.json` (модель не вызвала конвертер) — шаг «Оценка» завершается с причиной, разбор сессии при этом сохраняется.

Пример конфига с обычной страницей и доской слайдов:

```json
{
  "defaults": { "threshold": 85, "timeoutMin": 60 },
  "runs": [
    { "agent": "claude", "model": "sonnet", "source": "catalog.html" },
    { "agent": "opencode", "model": "opencode/kimi-k2.5", "source": "coffe-html/Nitro Coffee.html", "viewport": "1920x1080" }
  ]
}
```

## Конфиг

```json
{
  "defaults": { "threshold": 85, "timeoutMin": 60 },
  "runs": [
    { "agent": "claude", "model": "sonnet", "effort": "high", "threshold": 90, "source": ["catalog.png", "dashboard.png"] },
    { "agent": "opencode", "model": "deepseek/deepseek-v4.1-flash", "effort": "high", "source": "landing-bank.png" }
  ]
}
```

| Поле | Что означает |
|---|---|
| `agent` | `claude` (Claude Code) или `opencode` |
| `model` | модель агента; у OpenCode — `провайдер/модель` |
| `effort` | вариант рассуждений: `--effort` у Claude, `#effort` у OpenCode; необязательно |
| `threshold` | порог `score_layout` для задачи, 0–100 |
| `timeoutMin` | сколько ждать агента, минут |
| `source` | путь к файлу в `sources/` (`.png`, `.html`, `.pptx`, `.psd`/`.psb`, в том числе в подпапке) или их массив: массив раскрывается в прогон на каждый исходник |
| `viewport` | размер слайда `"ШxВ"` (например, `"1920x1080"`) для HTML-источников; необязательно |

Поля записи перекрывают `defaults`. До первого прогона конфиг проверяется целиком: неизвестный агент, отсутствующий исходник, порог вне 0–100 и запись без модели выводятся одним списком, и ничего не запускается. Нет `config.json` — сообщение «скопируйте `config.example.json`».

`effort` в имени отчёта и на странице есть всегда, даже когда в конфиге его нет. Без явного значения Claude берёт уровень из `~/.claude/settings.json` — `modelSettings.<модель>.effortLevel`, затем общий `effortLevel`, иначе `auto`; OpenCode — вариант `default`. Это разрешённое значение и попадает в имя и страницу.

## Что и где пишется

Рабочая папка прогона — `%TEMP%/figma-bench/<имя прогона>/`: туда копируется исходник, пишутся `mcp.json` и `opencode.json` (подключение этого `bin/figbridge.exe`), `log.jsonl`, `err.txt`, `score/score.json` и `score/result.png`. Папка вне репозитория, чтобы модель не читала `AGENTS.md` и `.claude/`.

В `results/` (в гит):

- `<YYYY-MM-DD-HHMM>-<модель>-<effort>-<исходник>-t<порог>.md` — отчёт прогона: параметры, ссылка на папку разбора сессии, итог (для доски — таблица по кадрам и худший кадр) и проходы `score_layout`, процесс, находки `score.json`, финальный ответ модели и оба скриншота с подписями;
- `screens/<имя отчёта>-source.png` и `screens/<имя отчёта>-result.png`;
- `<YYYY-MM-DD-HHMM>-summary.md` — сводка запуска, пишется и при Ctrl+C;
- `runs.jsonl` — по строке на прогон за всё время.

В `results/sessions/<имя прогона>/` (в `.gitignore`, пишется после завершения агента даже если оценка упала):

- `analysis.txt` и `analysis.json` — разбор сессии: время (модель / инструменты / ожидание), токены, вызовы по инструментам, стоимость реплик, повторы, ошибки и таймлайн;
- `dump.txt` — полный ход сессии по шагам: промпты, рассуждения, вызовы с аргументами и обрезанные результаты;
- `log.jsonl` и `err.txt` — сырой журнал агента и поток ошибок из рабочей папки прогона.

Ошибка разбора сессии прогон не роняет: шаг «Отчёт» помечается `⚠️` с причиной.

Модель в имени — часть после последнего `/`, исходник — имя файла без расширения (пробелы заменяются на `-`).

### Ручной разбор сессии

Любую сессию Claude Code или OpenCode (прогон харнеса или ручную из терминала) можно разобрать напрямую через `scripts/sessions/analyze-session.mjs`:

```bash
node scripts/sessions/analyze-session.mjs --list
node scripts/sessions/analyze-session.mjs --agent claude --project <папка запуска> --session <uuid>
node scripts/sessions/analyze-session.mjs --agent opencode --session <ses_...> --dump --max-result 4000
node scripts/sessions/analyze-session.mjs --help
```

## Как читать балл

`score_layout` даёт `total` 0–100: `structure` (рубрика A, до 70) + `0.3 × similarity` (B1–B4, 0–100). Порог из конфига — это порог для `total`; достигнут он или нет, видно в отчёте и сводке. Подробности частей A и B — в [RUBRIC.md](RUBRIC.md). Балл C (процесс) в `total` не входит: бенчмарк даёт для него всё нужное — вызовы, ошибки, `lint_layout`/`score_layout` и их баллы.

## Ограничения

- Один прогон за раз; Figma должна быть на экране, файл не переключать.
- Ctrl+C останавливает текущий прогон на любом шаге: он пишется в сводку как «прерван», сводка сохраняется.
- Агент с кодом ≠ 0, но с финальным ответом в журнале не выбрасывается: страница оценивается, в отчёте и сводке стоит ⚠️, причина (например, `provider.transport`) берётся из журнала.
- Переделки в журналах OpenCode считаются по литеральным `nodeId`/`nodeIds` в коде `execute`: если модель передала узел переменной, повторная правка не видна.
- Прогон, упавший у агента или на оценке, не останавливает остальные: в сводке он идёт строкой с причиной.

## Старые результаты

Прогоны 2026-11-25 и 2026-11-26 лежат в [`results/legacy/`](results/legacy/): те же картинки «эталон | результат» в `legacy/assets/` и отчёты, оценённые вручную по прежней рубрике.
