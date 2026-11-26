# Сверка скиллов с конспектом идей Figma

Каждая идея из [skills-digest.md](skills-digest.md) — где она в наших скиллах (`skills/`) или почему не перенесена. Сокращения: **L** — `figma-layout`, **C** — `figma-components`, **P** — `figma-plugin-api` (**P/ref** — его `references/fig-builder.md`), **R** — `figma-read`, **T** — делает сам типизированный инструмент.

| # | Где | Примечание |
|---|---|---|
| 1 | L «Before» 2 | |
| 2 | L «Before» 5 | источник шрифта у нас — картинка |
| 3 | L «Before» 5, P последний пункт, T | `create_tree` при отсутствующем шрифте называет ближайшие |
| 4 | L «Before» 1 | |
| 5 | — | неприменимо: облачные библиотеки и Code Connect; локальный аналог — шаг 1 L |
| 6 | L «Build» 3, T | корень экрана — auto-layout, секции внутри; `create_tree` сам ставит корень правее всего на странице |
| 7 | L «Build» 3, P «Contract» | экран — один вызов; в `use_figma` больше ~250 строк — по вызову на секцию |
| 8 | P «Contract» | id между вызовами — литералами; `Promise.all` |
| 9 | L «Build» 3, C | токены — см. 53–60 |
| 10 | C «What becomes what» | |
| 11 | C «What becomes what» | слоты с BOOLEAN — там же |
| 12 | C «Instances», L «Check» 2 | плейсхолдеры ищутся на скриншоте |
| 13 | L «Build» 4 (иконки), C (swap) | |
| 14 | L «Before» 6 | |
| 15 | L «Before» 6 | у нас — вырезка из эталона и `import_image` по `filePath` |
| 16 | L «Check» | |
| 17 | L «Check» 2 | шрифт — через `get_fonts` |
| 18 | L «Changing an existing screen» | |
| 19 | — | неприменимо: облачный захват `generate_figma_design`; замена — сравнение со скриншотом эталона |
| 20 | P «Contract» | |
| 21 | P «Contract», T | типизированные инструменты возвращают id всего созданного |
| 22 | P «Raw Plugin API», P/ref | `$fig` принимает hex |
| 23 | P «Raw Plugin API», P/ref | привязку переменных делает `$fig` |
| 24 | P «Raw Plugin API» | |
| 25 | P «Contract» | |
| 26 | — | неприменимо: у нас `figma.notify` работает (решение [2]) |
| 27 | P «Raw Plugin API» | |
| 28 | P «Raw Plugin API» | `resizeWithoutConstraints` не упомянут: секции не используются, наборы вариантов раскладывает инструмент |
| 29 | P «Raw Plugin API», T | `findPlacement`; типизированные инструменты ставят сами |
| 30 | P «Raw Plugin API» | |
| 31 | R «Rules», P «Contract» | |
| 32 | P «Raw Plugin API» | |
| 33 | P «Contract» | |
| 34 | P «Errors» | |
| 35 | L «Build» 4 | |
| 36 | P/ref | |
| 37–40 | P «Raw Plugin API», T | |
| 41 | P «Raw Plugin API», L «Build» 4, T | |
| 42 | P «Raw Plugin API» | следствие правила о FILL в обнимающем родителе |
| 43 | P «Raw Plugin API» | |
| 44 | L «Build» 4, P/ref | |
| 45 | L «Build» 4 (сетка — `WRAP`) | секции (`SECTION`) в процессе не используются |
| 46 | T, P/ref | `combine_as_variants` раскладывает сам; `$fig.variants` — дать `layoutMode` |
| 47 | C «What becomes what» | |
| 48 | — | неприменимо: ключи свойств ведут `$fig` и типизированные инструменты, модель передаёт имена |
| 49 | C «What becomes what» | |
| 50 | — | неприменимо: процесс не использует `detachInstance` |
| 51 | — | не перенесено: типизированные инструменты не задают `description`, рубрика его не требует |
| 52 | — | неприменимо: только локальные компоненты |
| 53 | — | неприменимо для эталонов: задача — экран, а не дизайн-система; при работе с токенами — P/ref |
| 54–56 | P/ref «Styles and variables» | |
| 57 | — | неприменимо: привязку к заливке делает `$fig` |
| 58–60 | — | неприменимо для эталонов: рубрика токенов не требует |
| 61 | P «Errors», L «Build» 5, T | типизированные: при ошибке ничего не создано |
| 62 | R «Order», L «Check» | |
| 63 | L «Check» 3 | |
| 64 | L «Build» 3, P «Building» | массив данных + функция-строитель |
| 65 | P «Errors» | |
| 66 | — | неприменимо: экран строится за 3–20 вызовов, журнал и протокол возобновления не нужны; удаление — по точным id (L «Changing…») |
| 67 | — | не перенесено: необязательно, типизированные инструменты `placeholder` не ставят |
| 68 | P «Building» | |
| 69 | P/ref | |
| 70 | P «Raw Plugin API» | |
