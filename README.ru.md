# figbridge

[English](README.md) | **Русский**

MCP-сервер для Figma с открытым исходным кодом и полным доступом на чтение и запись через локальный плагин — без REST API, без токена и без лимитов на запросы. Превращает картинки, HTML, PSD, PPTX или описание в редактируемые макеты Figma, а макеты — в код. Работает с Claude Code, OpenCode, Cursor, VS Code, GitHub Copilot и любым MCP-клиентом.

- **Чтение и запись** открытого файла Figma через локальный WebSocket. REST API Figma только читает и ограничен — 6 вызовов в месяц на Starter, 200 в день на Dev seat; figbridge его не использует.
- **Вёрстка из чего угодно:** по скриншоту (его замеряет `inspect_image`) или однопроходным конвертером из HTML, PSD/PSB и PPTX. В результате — auto-layout и компоненты, а не слои на ручных координатах.
- **Проверки качества:** `lint_layout` проверяет структуру, `score_layout` сравнивает экран с эталоном.
- **Скиллы**, которые учат модель собирать редактируемую вёрстку; сервер раздаёт их любому клиенту. Со скиллами Sonnet, Haiku, DeepSeek и Kimi получают 62–66 из 66 за структуру против 44–51 у большинства прогонов без них.
- **`use_figma`** выполняет скрипты Plugin API, совместимые со скиллами `figma-use` и билдером `$fig` от самой Figma.
- С одной Figma могут работать несколько AI-инструментов сразу. Написан на Go, распространяется через npm.

## Быстрый старт

1. **Подключите сервер.** Claude Code — сервер и скиллы одной командой:

   ```
   /plugin install figbridge --marketplace neyasbltb88/figbridge
   ```

   Любой другой MCP-клиент:

   ```json
   {
     "mcpServers": {
       "figbridge": { "command": "npx", "args": ["-y", "@neyasbltb_88/figbridge"] }
     }
   }
   ```

   Конфиги для Cursor, VS Code, OpenCode и параметры сервера: [docs/installation.ru.md](docs/installation.ru.md).

2. **Установите плагин Figma.** В Figma Desktop: **Plugins → Development → Import plugin from manifest**, выберите `manifest.json` из [plugin.zip](https://github.com/neyasbltb88/figbridge/releases) и запустите плагин в своём файле.

3. **Поставьте задачу AI-инструменту**, например:

   - *Сверстай `reference.png` на новой странице с auto-layout и компонентами и проверь через `score_layout` (85+).*
   - *Перенеси `landing.html` (или `design.psd`, `deck.pptx`) в редактируемый макет Figma.*
   - *Собери секцию тарифов с тремя карточками и переключателем «Месяц / Год»; сделай карточку компонентом с вариантами.*
   - *Сверстай выделенный фрейм как React/Tailwind-компонент с точными отступами, типографикой и цветами.*
   - *Проверь выделенный фрейм через `lint_layout` и исправь найденное.*

## Документация

- [Установка и настройка](docs/installation.ru.md) — конфиги клиентов, плагин, флаги сервера, частые проблемы
- [Инструменты](docs/tools.ru.md) — все инструменты и MCP-промпты, `use_figma`, набор `--tools all`
- [Скиллы](docs/skills.ru.md) — какой скилл когда загружать, подключение в разных клиентах, результаты бенчмарка
- [Конвертеры](docs/converters.ru.md) — HTML, PSD/PSB и PPTX в Figma: что получается, что поддерживается, CLI
- [Разработка](docs/development.ru.md) — сборка из исходников, команда `score`, тесты
- [Бенчмарк](benchmark/README.ru.md) — прогоны моделей на эталонных экранах и как они оцениваются

## Похожие проекты

- [magic-spells/figma-mcp-bridge](https://github.com/magic-spells/figma-mcp-bridge)
- [grab/cursor-talk-to-figma-mcp](https://github.com/grab/cursor-talk-to-figma-mcp)
- [gethopp/figma-mcp-bridge](https://github.com/gethopp/figma-mcp-bridge)

## Участие в разработке

Issues и PR приветствуются.
