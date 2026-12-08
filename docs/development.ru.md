# Разработка: запуск из исходников

[English](development.md) | **Русский**

Соберите сервер и плагин сами вместо npm-пакета и `plugin.zip`.

## Требования

- [Go](https://go.dev/dl/) 1.26.1 или новее
- [Node.js](https://nodejs.org/) 18 или новее
- Figma Desktop (в браузерной версии плагины для разработки не импортируются)

## Сборка

```bash
npm run install:plugin   # один раз: зависимости плагина
npm run build            # сервер + плагин
npm run build:server     # только сервер → bin/figbridge (bin/figbridge.exe на Windows)
npm run build:plugin     # только плагин → plugin/dist/
```

На Windows `build:server` также создаёт рядом с бинарником две обёртки для запуска: `bin/figbridge.cmd` (cmd, PowerShell) и `bin/figbridge` (Git Bash). В них записан абсолютный путь к бинарнику: скопируйте их в любую папку из `PATH`, чтобы запускать `figbridge` из любой консоли. Копировать заново нужно, только если вы переместили репозиторий.

После получения новых изменений снова выполните `npm run build`; Figma подхватит пересобранный плагин при следующем запуске.

## Подключение сборки

Настройте AI-инструмент как в разделе [Установка](installation.ru.md#1-подключите-сервер-к-ai-инструменту), указав вместо `npx -y @neyasbltb_88/figbridge` абсолютный путь к бинарнику (на Windows — с `.exe`, например `C:/path/to/figbridge/bin/figbridge.exe`):

```bash
claude mcp add -s user figbridge -- /absolute/path/to/figbridge/bin/figbridge
opencode mcp add --global figbridge -- /absolute/path/to/figbridge/bin/figbridge
```

```json
{
  "mcpServers": {
    "figbridge": {
      "command": "/absolute/path/to/figbridge/bin/figbridge"
    }
  }
}
```

Импортируйте плагин из `plugin/dist/manifest.json` (**Plugins → Development → Import plugin from manifest**), запустите его в файле Figma и перезапустите AI-инструмент. Когда сервер запущен, плагин показывает **Connected**.

## Оценка экрана из командной строки

`figbridge score` запускает `score_layout` без AI-инструмента — для бенчмарков и калибровки. Figma должна быть открыта с запущенным плагином; команда обращается к серверу, который уже слушает порт `1994`, или сама становится им.

```bash
bin/figbridge score --node 92:4788 --ref benchmark/sources/catalog.png --out .claude/tmp/score
bin/figbridge score --page "Catalog" --ref benchmark/sources/catalog.png
```

`--node` — корневой фрейм; `--page` берёт самый большой фрейм верхнего уровня этой страницы, кроме `Components`, или фрейм с именем из `--name`. Отчёт печатается как JSON; `--out` ещё сохраняет `score.json` и `result.png` (корень, отрисованный в ширину эталона; эталон в 2 или 3 раза шире корня считается Retina-снимком и сравнивается в 1×). Код выхода 1 при ошибке, 2 при неверных флагах.

У конвертеров тоже есть подкоманды — см. [Конвертеры](converters.ru.md).

## Тесты

```bash
go build ./... && go vet ./... && go test ./...   # сервер
cd plugin && node --test test/*.test.ts           # плагин
```

Бенчмарк вёрстки — прогоны моделей на эталонных экранах: [`benchmark/README.ru.md`](../benchmark/README.ru.md).
