# Рантайм `use_figma`: что поверх публичного Plugin API

Это ТЗ для `use_figma` в figma-mcp-go: что должен уметь наш плагин, чтобы код, написанный по правилам скиллов Figma, выполнялся без правок.

Источники:

- `skills/figma-use/references/plugin-api-standalone.d.ts` (конец файла, раздел «use_figma Conveniences» в `plugin-api-standalone.index.md`);
- `skills-figquery/figma-use/references/fig-builder.md` и `.d.ts` того же каталога;
- правила `figma-use` в обоих вариантах.

Сравнение шло с `@figma/plugin-typings` 1.143.0 (последняя на npm на 2026-11-25).

## Два варианта скиллов — два рантайма

В репозитории Figma две ветки скиллов:

| Каталог | Кто читает | Стиль кода |
|---|---|---|
| `skills/` | Claude Code, Copilot, остальные клиенты | Plugin API + «удобства»: `createAutoLayout`, `node.set/query`, `node.screenshot` |
| `skills-figquery/` | только Cursor | Декларативный билдер `$fig.*`: модель описывает план дерева, рантайм сам грузит шрифты, ставит свойства в правильном порядке, создаёт всё одним проходом и возвращает id |

`$fig` важен для нашей цели. Он снимает почти все ошибки, на которых спотыкаются слабые модели:

- забытая загрузка шрифта;
- `FILL` до `appendChild`;
- `resize()` после sizing;
- не возвращённые id.

По сути это то же, что планировавшийся в [3] `create_tree`, только в виде JS. Сама Figma называет `$fig` «security boundary»: он есть только в рантаймах evals/assistant/mcp-server, а обычным плагинам недоступен. Значит, у нас это полифилл целиком.

## Контракт вызова

| Что | Поведение у Figma | Что делать нам |
|---|---|---|
| Обёртка кода | Код — plain JS, автоматически оборачивается в async-функцию; разрешены top-level `await` и `return`; IIFE и `figma.closePlugin()` не нужны | `new AsyncFunction('figma', '$fig', code)` или эквивалент — проверить в спайке [2] |
| Результат | Значение `return` сериализуется в JSON. Для чистых `$fig`-скриптов без `return` возвращается `FigDoneResult` `{created, updated, deleted}` (карты `id → name`) | То же |
| `console.log` | В ответ не попадает | Можно отдавать отдельным полем `logs` (у нас это не мешает) или промолчать; решение в [2] |
| Ошибки | Перехватываются; в ответе `safeToRetryWithoutCanvasRead: true/false` — можно ли повторить исправленный скрипт без перечитывания холста | `false`, если за время вызова был хотя бы один `documentchange`, иначе `true` |
| Страница | В начале каждого вызова контекст сбрасывается на **первую** страницу; переключение — только `await figma.setCurrentPageAsync(page)`; присваивание `figma.currentPage = …` бросает ошибку | Решено в [2]: не сбрасывать. Синхронное присваивание у нас тоже запрещено (`documentAccess: dynamic-page` в манифесте) — поведение совпадает |
| `figma.notify()` | Бросает «not implemented» | Оставляем рабочим |
| Состояние между вызовами | Не сохраняется: JS-переменные и plan-хендлы `$fig` живут один вызов; id передаются строковыми литералами | Так и есть естественно |
| Размер | Весь JSON запроса ≤ 100 KiB; base64 изображений в коде запрещён | Проверка в Go-сервере |
| Параметры инструмента | `code`, `skillNames` (только логирование, через запятую; префикс `resource:` для скиллов из MCP resources), `fileKey`, `sessionId` (если был `create_session`) | Принимать все; кроме `code` — игнорировать (логировать `skillNames`) |

## Расширения узлов и `figma` (вариант `skills/`)

| API | Семантика | Полифилл |
|---|---|---|
| `figma.createAutoLayout(direction?, props?)` | Фрейм с `layoutMode` = direction (по умолчанию `HORIZONTAL`), обе оси HUG (`primaryAxisSizingMode`/`counterAxisSizingMode = 'AUTO'`). Props — первым или вторым аргументом, применяются через `set()`. Дети сразу могут ставить `FILL` после `appendChild` | Простой |
| `node.set(props)` | Ставит несколько свойств и возвращает `this`. `layoutMode` всегда применяется первым, независимо от порядка ключей. `width`/`height` идут через `resize()`, недостающее измерение берётся текущим. Если значение — хендл стиля `$fig.getStyle()` (маркер `_type`), то `fills`/`strokes`/`effects`/`layoutGrids`/`textStyle` маршрутизируются в `*StyleId`. Хендл переменной с реальным id маршрутизируется в `setBoundVariable` | Средний: порядок применения + маршрутизация стилей и переменных |
| `node.query(selector)` → `QueryResult` | CSS-подобный поиск в поддереве (без самого узла). Глобального `figma.query` нет | Сложный: свой парсер селекторов |
| `node.matches(selector)` | Проверка узла на соответствие селектору | Из того же парсера |
| `QueryResult` | `length`, `first()`, `last()`, `toArray()`, `each(fn)` (возвращает себя), `map(fn)`, `filter(fn)` (новый `QueryResult`), `values(keys)` (`[{key: value}]`, ключи — dot-path), `set(props)` (на всех), `query(selector)` (подзапрос), итерация `for…of` | Средний |
| `node.tree({maxDepth, maxChildren, fields})` | Строка: дерево с отступами; `fields` с проекцией путей | Простой |
| `await node.screenshot({scale, contentsOnly})` | PNG узла уходит в ответ инструмента. `scale` по умолчанию 0.5 с ограничением 1024 px по большей стороне; явный `scale` ограничение снимает. `contentsOnly` по умолчанию `true` у узла (`false` — с перекрывающими соседями). Подпись: `"<name> (<W>x<H> at <x>,<y>).png"` | `exportAsync` + накопление в буфер вызова |
| `node.placeholder` | Мерцающий оверлей «идёт работа»; скиллы ставят `true` на секции-заготовки и обязаны снять | Публичного API для оверлея нет: хранить флаг (pluginData), визуально — опционально; при ответе предупреждать об оставленных `placeholder = true` |
| `figma.io.write(path, data)` | Записывает изображение или данные (`Uint8Array \| string`) в ответ инструмента | Тот же буфер, что у `screenshot` |
| `page.findPlacement({width, height})` | Свободное место на текущей странице для нового узла верхнего уровня; `Rect` или `null`; на неактивной странице бросает ошибку | Простой: справа от самого правого узла с отступом |

### Синтаксис селекторов (`query`/`matches`)

- Тип: `FRAME`, `TEXT`, `RECTANGLE`, `ELLIPSE`, `COMPONENT`, `INSTANCE`, `SECTION`… — регистр не важен; `*` — любой.
- Атрибуты:
  - точное совпадение `[name="Card"]`, `[visible=true]`, `[opacity=0.5]`;
  - подстрока `*=`, начало `^=`, конец `$=`;
  - dot-path `[fills.0.type=SOLID]` и wildcard-индекс `[fills.*.type=SOLID]`;
  - инстансы `[mainComponent=2:5]`, `[mainComponent.name="Button"]`.
- Значения: строки в кавычках; булевы, числа, enum-токены и id вида `2:5` — без кавычек; id с `;` — в кавычках; внутри кавычек экранирование `\"` и `\\`.
- Комбинаторы: `A > B`, `A B`, `A + B`, `A ~ B`.
- Псевдоклассы: `:first-child`, `:last-child`, `:nth-child(n)`, `:not(…)`, `:is(…)`, `:where(…)`.
- Id: `#2:5` или «голый» GUID.
- Перечисление через запятую — объединение.

## Билдер `$fig` (вариант `skills-figquery/`)

Глобальный объект в `use_figma`. Каждый вызов достраивает **план** — дерево лёгких plan-узлов. В Figma ничего не создаётся до материализации. Она происходит автоматически в конце скрипта или явно по `await $fig.done()`.

При материализации рантайм:

1. собирает все `fontName` плана и грузит их одним пакетом;
2. создаёт узлы и применяет свойства в правильном порядке (`layoutMode` до sizing; `appendChild` до `FILL`);
3. выполняет перемещения, градиенты и изображения;
4. в самом конце делает скриншоты;
5. возвращает `FigDoneResult`.

### Создание — сигнатура `(opts?, children?)`

| Метод | Узел |
|---|---|
| `$fig.frame`, `$fig.autoLayout` (HUG по обеим осям, по умолчанию `HORIZONTAL`) | `FRAME` |
| `$fig.rectangle`, `ellipse`, `polygon`, `star`, `line`, `vector`, `text`, `section`, `slice`, `page` | соответствующий тип |
| `$fig.component(opts, children)` | главный компонент |
| `$fig.instance(compRef, opts)` | инстанс; `compRef` — plan-узел компонента, id узла или ключ библиотеки; `opts.props` — значения свойств и выбор варианта по имени оси |
| `$fig.svg(str, opts)`, `$fig.svgComponent(str, opts)` | дерево из SVG / компонент из SVG |
| `$fig.group`, `union`, `subtract`, `intersect`, `exclude` | группа / булева операция над `children` |
| `$fig.variants(opts, children)` | `combineAsVariants`. **Не раскладывает** варианты — они остаются в (0,0); раскладку в сетку делает скрипт после `done()` по измеренным размерам |

`planNode.screenshot(opts?)` — шаг плана, а не Promise: возвращает сам узел, кадр снимается при материализации. Умолчание `contentsOnly` здесь **`false`** (с перекрывающими соседями) — в отличие от `node.screenshot()`, где оно `true`. На `FigQueryResult` `.screenshot({max})` снимает каждый узел выборки.

Plan-узлы **цепочечные**: `card.text({...})` добавляет ребёнка в `card` и возвращает ребёнка. `.set()` и `.screenshot()` возвращают тот же узел.

Свойства компонентов объявляются на слое внутри `$fig.component`: `layer.textProp(name)`, `.booleanProp(name)`, `.instanceSwapProp(name)`. Значение по умолчанию берётся из слоя. В наборе вариантов одноимённые свойства схлопываются в одно. Вне компонента вызов бросает ошибку.

### Ссылки на существующее и изменения

| Метод | Смысл |
|---|---|
| `$fig.get(idOrKey)` | Обёртка существующего узла (или ключа библиотеки — у нас только локальные id) |
| `$fig.query(selector, scope?)` → `FigQueryResult` | Тот же синтаксис селекторов; `.length/.first/.last/.each/.set/.remove/.filter/.map/.values/.toArray/.screenshot({max})` (по умолчанию не больше 5 скриншотов, превышение — ошибка, без молчаливой обрезки) |
| `$fig.set(target, props)`, `$fig.delete(...nodes)`, `$fig.move(target, parent, index?)`, `$fig.clone(target, props?)`, `$fig.add/append(parent, child)`, `$fig.addAt(parent, i, child)`, `$fig.replace(old, new)`, `$fig.reorder(parent, children)`, `$fig.gradient(node, type, stops, transform?)`, `$fig.image(node, hash, scaleMode?)` | Операции ставятся в очередь и применяются при материализации |
| Методы plan-узла | `.set`, `.remove`, `.clone`, `.moveTo`, `.reorderChildren`, `.replace`, `.add/.append/.addAt`, `.gradient`, `.image`, `.query` (строковые селекторы — только после материализации), `.screenshot`, `.node` (реальный `SceneNode` или `null` до `done()`), `.id` (реальный id после `done()`) |

### Стили и переменные

- Стили: `$fig.paintStyle/textStyle/effectStyle/gridStyle({name, …})` и `$fig.getStyle(nameOrId)`. Хендл подставляется прямо в свойство: `fills: brand`, `textStyle: heading`. Рантайм сам переводит его в `*StyleId`. У хендлов есть `.set`, `.remove`, `.id`, `.style`.
- Переменные:
  - создание и получение: `$fig.varCollection({name, modes})`, `$fig.getVarCollection`, `$fig.getVar`, `coll.colorVar/numVar/boolVar/stringVar({name, values, scopes, codeSyntax})`, `coll.getVar`;
  - запись: `variable.value(mode, v)` / `.setValues(map)`;
  - алиас: хендл переменной в `values` другой;
  - привязка: хендл прямо в свойство → `setBoundVariable` / `…ForPaint` / `…ForEffect` / `…ForLayoutGrid`. `cornerRadius: numVar` привязывает все четыре угла.

### Ограничения, которые проверяет рантайм

- У корня плана не может быть `FILL`: страница не auto-layout. Секция с `FILL` должна быть прикреплена к auto-layout родителю до материализации.
- Все созданные корни материализуются, даже если переменная не использована. «Черновики» нужно удалять из скрипта, а не оставлять.
- Несколько `.screenshot()` одного узла дают один и тот же кадр (снимаются после всех изменений, подпись совпадает).

## Что ещё упоминают скиллы

- `figma.util.solidPaint('#2563eb80')`, `figma.util.rgb/rgba` — **публичный** API, полифилл не нужен (проверить наличие в рантайме плагина).
- `figma.createAutoLayout`, `QueryResult`, `ScreenshotOptions`, `Fig*` — **нет** в `@figma/plugin-typings` 1.143.0. Остальные различия typings (`transform3d`, слоты, motion) — новые возможности Figma. Если в рантайме плагина их нет, скрипт получит понятную ошибку, полифиллить их не нужно.
- `create_session` — у нас не нужен.

## Объём для [2]

1. Обязательно для совместимости с `skills/`: обёртка вызова, ошибки с `safeToRetryWithoutCanvasRead`, `createAutoLayout`, `set`, `query`/`matches`/`QueryResult`, `tree`, `screenshot`, `io.write`, `placeholder`, `findPlacement`.
2. Для совместимости с `skills-figquery/` и **для слабых моделей**: `$fig`. Это крупная часть, примерно как всё остальное вместе. Предлагается реализовать его в [2] как основу, а в [3] сделать `create_tree` JSON-формой того же плана: один движок материализации для JS и для типизированного инструмента.
