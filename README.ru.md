# figma-mcp-go

Figma MCP — бесплатно и без ограничений на запросы

MCP-сервер для Figma с открытым исходным кодом и полным доступом на чтение и запись через плагин — без REST API и без лимитов. Превращайте текст в макеты, а макеты — в настоящий код. Работает с Cursor, Claude, GitHub Copilot и любым AI-инструментом с поддержкой MCP.

**Основное**
- Не нужен токен Figma API
- Нет ограничений на число запросов — подходит для бесплатного тарифа
- **Чтение и запись** живых данных Figma через плагин-мост
- Поддерживает несколько AI-инструментов одновременно
- Написан на Go, распространяется через npm

https://github.com/user-attachments/assets/17bda971-0e83-4f18-8758-8ac2b8dcba62

---

## Зачем это нужно

Большинство MCP-серверов для Figma работают через **Figma REST API**.

Звучит нормально… пока не упираешься вот в это:

| Тариф | Лимит |
|-------|-------|
| Starter / View / Collab | **6 вызовов инструментов в месяц** |
| Pro / Org (Dev seat) | 200 вызовов инструментов в день |
| Enterprise | 600 вызовов инструментов в день |

Если вы экспериментируете с AI-инструментами, этот лимит закончится за считаные минуты.

У меня не было денег на тариф с лимитами повыше.
Поэтому я сделал решение, которое **вообще не использует API**.

---

## Установка и настройка

Установка через `npx` — собирать ничего не нужно. Посмотрите видео по настройке или выполните шаги ниже.

[![Смотреть видео](https://img.youtube.com/vi/DjqyU0GKv9k/sddefault.jpg)](https://youtu.be/DjqyU0GKv9k)
*Смотреть видео*

### 1. Настройте AI-инструмент

**Claude Code CLI**
```bash
claude mcp add -s project figma-mcp-go -- npx -y @vkhanhqui/figma-mcp-go@latest
```

**.mcp.json** (Claude и другие инструменты с поддержкой MCP)
```json
{
  "mcpServers": {
    "figma-mcp-go": {
      "command": "npx",
      "args": ["-y", "@vkhanhqui/figma-mcp-go"]
    }
  }
}
```

**.vscode/mcp.json** (Cursor / VS Code / GitHub Copilot)
```json
{
  "servers": {
    "figma-mcp-go": {
      "type": "stdio",
      "command": "npx",
      "args": [
        "-y",
        "@vkhanhqui/figma-mcp-go"
      ]
    }
  }
}
```

**OpenCode CLI** (добавьте `--global`, чтобы сервер был доступен во всех проектах)
```bash
opencode mcp add figma-mcp-go -- npx -y @vkhanhqui/figma-mcp-go@latest
```

**opencode.json** (в корне проекта или `~/.config/opencode/opencode.json` для всех проектов)
```json
{
  "$schema": "https://opencode.ai/config.json",
  "mcp": {
    "servers": {
      "figma-mcp-go": {
        "type": "local",
        "command": ["npx", "-y", "@vkhanhqui/figma-mcp-go"]
      }
    }
  }
}
```

### 2. Установите плагин Figma

1. В Figma Desktop: **Plugins → Development → Import plugin from manifest**
2. Выберите `manifest.json` из [plugin.zip](https://github.com/vkhanhqui/figma-mcp-go/releases)
3. Запустите плагин в любом файле Figma

---

## Скиллы

Скиллы учат модель пользоваться инструментами правильно. Прежде всего — верстать экран по картинке так, чтобы результат можно было редактировать: auto-layout вместо ручных координат, абзац одним текстовым узлом, компоненты и инстансы для всего повторяющегося.

| Скилл | Когда загружать |
|-------|-----------------|
| `figma-layout` | перед вёрсткой экрана, секции или карточки по картинке или описанию |
| `figma-components` | перед сборкой всего, что повторяется или имеет состояния |
| `figma-plugin-api` | перед первым вызовом `use_figma`, который меняет файл |
| `figma-read` | перед изучением или разбором макета |

Скиллы лежат в [`skills/`](skills/). Сервер раздаёт их и сам, так что они доступны в любом клиенте:

- **MCP resources** `skill://<name>/SKILL.md` и `skill://<name>/references/<file>`;
- **MCP prompts** с именами скиллов;
- `instructions` сервера (приходят в `initialize`) говорят модели, какой скилл читать перед какой работой.

### Claude Code

Плагин ставит MCP-сервер и скиллы одной командой (Claude Code 2.1.275 и новее):

```
/plugin install figma-mcp-go --marketplace vkhanhqui/figma-mcp-go
```

В старых версиях: `/plugin marketplace add vkhanhqui/figma-mcp-go`, затем `/plugin install figma-mcp-go@figma-mcp-go`. Плагин запускает сервер через `npx`. При первом запуске пакет скачивается, и это может занять больше 30 секунд — дольше, чем Claude Code ждёт подключения; тогда переподключитесь командой `/mcp`. Если сервер уже добавлен через `claude mcp add`, удалите его или оставьте и используйте плагин только ради скиллов.

### OpenCode

OpenCode загружает скиллы из `.claude/skills` проекта и домашнего каталога, а также из путей, указанных в конфиге. Укажите ему скиллы из клона этого репозитория:

**opencode.json**
```json
{
  "$schema": "https://opencode.ai/config.json",
  "skills": { "paths": ["/absolute/path/to/figma-mcp-go/skills"] }
}
```

или скопируйте четыре каталога `skills/figma-*` в `~/.claude/skills/`.

### Другие клиенты

Клиенты без поддержки скиллов получают `instructions` и берут скилл как resource `skill://figma-layout/SKILL.md` или как prompt `figma-layout`. Если клиент не показывает ни того, ни другого, вставьте текст скилла в разговор или в системный промпт.

### Результаты

Три эталонных экрана ([`evals/layout/`](evals/layout/)), сверстанных по картинке; оценка — `lint_layout` (структура, из 66):

| Модель | без скиллов | со скиллами |
|--------|-------------|-------------|
| Claude Sonnet 5.5 (Claude Code) | 47–51 | 64–66 |
| DeepSeek V4.1 Flash (OpenCode) | 51–66 | 66 |
| Kimi for Coding (OpenCode) | 51 | 66 |
| Claude Haiku 5.5 (субагент Claude Code) | 44–51 | 62–66 |

Со скиллами каждый законченный прогон собрал повторяющиеся элементы на компонентах и инстансах и, кроме двух прогонов Haiku (catalog — 1282 px в высоту вместо 1316, landing-bank — 4979 вместо 4880), попал в размер эталона. Без скиллов большинство прогонов не создали ни одного компонента. Подробности, скриншоты рядом с эталонами и цена прогонов — в [`evals/layout/results/2026-11-25-summary.md`](evals/layout/results/2026-11-25-summary.md).

---

## Локальный запуск (из исходников)

Соберите сервер и плагин сами вместо npm-пакета и `plugin.zip`.

### Требования

- [Go](https://go.dev/dl/) 1.26.1 или новее
- [Bun](https://bun.sh/)
- [Node.js](https://nodejs.org/) 18 или новее
- Figma Desktop (в браузерной версии плагины для разработки не импортируются)

### 1. Сборка

В корне репозитория один раз установите зависимости плагина:

```bash
npm run install:plugin
```

Затем соберите:

```bash
npm run build          # сервер + плагин
npm run build:server   # только сервер → bin/figma-mcp-go (bin/figma-mcp-go.exe на Windows)
npm run build:plugin   # только плагин → plugin/dist/ (manifest.json, code.js, index.html)
```

На Windows `build:server` также создаёт рядом с бинарником две обёртки для запуска: `bin/figma-mcp-go.cmd` (cmd, PowerShell) и `bin/figma-mcp-go` (Git Bash). В них записан абсолютный путь к бинарнику, поэтому их можно скопировать в любую папку из `PATH` и запускать `figma-mcp-go` из любой консоли. При пересборке бинарник обновляется на том же месте, так что скопированные обёртки продолжают работать; копировать их заново нужно, только если вы переместили репозиторий.

### 2. Настройте AI-инструмент

Укажите вместо `npx` собранный бинарник по абсолютному пути.

**Claude Code CLI**
```bash
claude mcp add -s user figma-mcp-go -- /absolute/path/to/figma-mcp-go/bin/figma-mcp-go
```

**.mcp.json**
```json
{
  "mcpServers": {
    "figma-mcp-go": {
      "command": "/absolute/path/to/figma-mcp-go/bin/figma-mcp-go"
    }
  }
}
```

**OpenCode CLI**
```bash
opencode mcp add --global figma-mcp-go -- /absolute/path/to/figma-mcp-go/bin/figma-mcp-go
```

**opencode.json**
```json
{
  "$schema": "https://opencode.ai/config.json",
  "mcp": {
    "servers": {
      "figma-mcp-go": {
        "type": "local",
        "command": ["/absolute/path/to/figma-mcp-go/bin/figma-mcp-go"]
      }
    }
  }
}
```

На Windows добавьте к пути `.exe`, например `C:/path/to/figma-mcp-go/bin/figma-mcp-go.exe`.

### 3. Установите плагин Figma

1. В Figma Desktop: **Plugins → Development → Import plugin from manifest**
2. Выберите `plugin/dist/manifest.json`
3. Запустите плагин в любом файле Figma и перезапустите AI-инструмент

Когда сервер запущен, плагин показывает **Connected**. Не закрывайте плагин во время работы: если его закрыть, соединение пропадёт. Сервер слушает порт `1994`, поэтому этот порт должен быть свободен.

После получения новых изменений снова выполните `npm run build`. Figma подхватит пересобранный плагин при следующем запуске.

### 4. Оценка экрана из командной строки

`figma-mcp-go score` запускает `score_layout` без AI-инструмента — для бенчмарков и калибровки. Figma должна быть открыта с запущенным плагином; команда обращается к серверу, который уже слушает порт `1994`, или сама становится им.

```bash
bin/figma-mcp-go score --node 92:4788 --ref evals/layout/catalog/reference.png --out .claude/tmp/score
bin/figma-mcp-go score --page "Catalog" --ref evals/layout/catalog/reference.png
```

`--node` — корневой фрейм, или `--page` — самый большой фрейм верхнего уровня этой страницы, кроме `Components`. Отчёт печатается как JSON; `--out` ещё сохраняет `score.json` и `result.png` (корень, отрисованный в ширину эталона; эталон в 2 или 3 раза шире корня считается Retina-снимком и сравнивается в 1×). Код выхода 1 при ошибке, 2 при неверных флагах.

---

## Доступные инструменты

### Выполнение кода — `use_figma`

| Инструмент | Описание |
|------------|----------|
| `use_figma` | Выполняет JavaScript через Plugin API Figma в открытом файле |

`use_figma` повторяет контракт одноимённого инструмента родного MCP Figma, поэтому скрипты, написанные по правилам скиллов Figma `figma-use`, выполняются здесь без правок:

- код — обычный JS с top-level `await` и `return`; возвращённое значение приходит как JSON, узлы — как `{id, name, type}`, вывод `console.log` — отдельным блоком;
- рантайм добавляет к публичному Plugin API удобства из рантайма Figma: `figma.createAutoLayout()`, `node.set()`, `node.query()` / `node.matches()` с CSS-подобными селекторами, `node.tree()`, `await node.screenshot()` и `figma.io.write()` (картинки приходят в ответе), `node.placeholder`, `page.findPlacement()`;
- есть и билдер `$fig` из варианта скиллов для Cursor: он сам грузит шрифты, ставит свойства в правильном порядке и строит всё дерево за один проход;
- при ошибке в ответе есть `safeToRetryWithoutCanvasRead` — мог ли скрипт изменить документ до падения;
- один вызов — один шаг отмены (Ctrl+Z).

Отличия от родного: скрипт выполняется в файле, открытом в Figma (`fileKey` игнорируется), на той странице, где сейчас пользователь; принимаются только id из этого файла, ключей библиотек нет.

Как выключить: запустить сервер с `--no-exec` (или задать `FIGMA_MCP_NO_EXEC=1`) — инструмент не предлагается вовсе; снять галочку **Allow code execution** в окне плагина — вызовы отклоняются.

Скриншотам (`node.screenshot()`, `get_screenshot`, `save_screenshots`) нужно окно Figma на экране: пока оно свёрнуто или закрыто другими окнами, Figma не рендерит экспорт, и вызов через 20 с завершается ошибкой с подсказкой.

### Запись — создание

| Инструмент | Описание |
|------------|----------|
| `create_frame` | Создаёт фрейм; по желанию — с auto-layout, заливкой и родителем |
| `create_rectangle` | Создаёт прямоугольник; по желанию — с заливкой и скруглением углов |
| `create_ellipse` | Создаёт эллипс или круг |
| `create_text` | Создаёт текстовый узел (шрифт загружается автоматически) |
| `import_image` | Декодирует изображение из base64 и вставляет его как заливку прямоугольника |

### Запись — изменение

| Инструмент | Описание |
|------------|----------|
| `set_text` | Меняет текст существующего узла TEXT |
| `set_fills` | Задаёт узлу сплошную заливку (hex) |
| `set_strokes` | Задаёт узлу цвет и толщину сплошной обводки |
| `move_nodes` | Перемещает узлы в абсолютную позицию x/y |
| `resize_nodes` | Меняет ширину и/или высоту узлов |
| `rename_node` | Переименовывает узел |
| `clone_node` | Клонирует узел; по желанию — с новой позицией или другим родителем |

### Запись — удаление

| Инструмент | Описание |
|------------|----------|
| `delete_nodes` | Безвозвратно удаляет один или несколько узлов |

### Документ и выделение

| Инструмент | Описание |
|------------|----------|
| `get_document` | Полное дерево текущей страницы |
| `get_metadata` | Имя файла, страницы, текущая страница; с `nodeId` — поддерево в XML (id, имя, тип, позиция, размер) |
| `get_pages` | Все страницы (ID и имена) — быстро, без загрузки дерева |
| `get_selection` | Выделенные сейчас узлы |
| `get_node` | Один узел по ID |
| `get_nodes_info` | Несколько узлов по ID |
| `get_design_context` | Дерево ограниченной глубины для узла (`nodeId`), выделения или страницы с уровнем детализации `detail` (`minimal`/`compact`/`full`); показывает auto-layout, sizing, заливки-картинки и градиенты |
| `search_nodes` | Поиск узлов по части имени и/или типу внутри поддерева |
| `scan_text_nodes` | Все текстовые узлы в поддереве |
| `scan_nodes_by_types` | Узлы заданных типов |
| `get_viewport` | Центр, масштаб и видимые границы текущей области просмотра |

### Стили и переменные

| Инструмент | Описание |
|------------|----------|
| `get_styles` | Стили заливок, текста, эффектов и сеток |
| `get_variable_defs` | Коллекции переменных и их значения; с `nodeId` — переменные и стили, которые использует поддерево |
| `get_local_components` | Все компоненты и наборы компонентов со свойствами вариантов |
| `get_annotations` | Аннотации Dev Mode |
| `get_fonts` | Все шрифты на текущей странице, по частоте использования |
| `get_reactions` | Реакции прототипа (взаимодействия) узла |

### Экспорт

| Инструмент | Описание |
|------------|----------|
| `get_screenshot` | Экспорт узла (`nodeId`), нескольких узлов или выделения — приходит изображениями с подписью |
| `save_screenshots` | Экспорт изображений на диск (на стороне сервера, без вызовов API) |
| `inspect_image` | Замеры картинки-эталона с диска: размер, полосы секций, палитра, строки текста с межстрочным интервалом; вырезка части (с закраской указанных областей) — посмотреть поближе или импортировать как фото |
| `score_layout` | Оценка свёрстанного экрана по эталону (файл или узел на холсте): `total` 0–100 = структура (`lint_layout`) + сходство (секции, элементы, размеры, цвета, типографика, SSIM) и список расхождений с узлами, где их исправлять |

### MCP-промпты

| Промпт | Описание |
|--------|----------|
| `figma-layout`, `figma-components`, `figma-plugin-api`, `figma-read` | [Скиллы](#скиллы) |
| `text_replacement_strategy` | Замена текста в макете по частям |
| `annotation_conversion_strategy` | Перевод ручных аннотаций в нативные аннотации Figma |
| `swap_overrides_instances` | Перенос переопределений между экземплярами компонентов |
| `reaction_to_connector_strategy` | Построение схем пользовательских сценариев по реакциям прототипа |

---

## Похожие проекты

- [magic-spells/figma-mcp-bridge](https://github.com/magic-spells/figma-mcp-bridge)
- [grab/cursor-talk-to-figma-mcp](https://github.com/grab/cursor-talk-to-figma-mcp)
- [gethopp/figma-mcp-bridge](https://github.com/gethopp/figma-mcp-bridge)

---

## Участие в разработке

Issues и PR приветствуются.
