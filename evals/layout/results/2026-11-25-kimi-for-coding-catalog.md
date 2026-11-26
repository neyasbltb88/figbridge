# Kimi for Coding (`kimi-code-plan-global/kimi-for-coding`) · catalog

- Харнес: OpenCode 2.2.2 (`opencode run`); сервер figma-mcp-go из ветки `feature/layout-skills-4`.
- Эталон: `evals/layout/catalog/reference.png` (1280×1316), модели дана только картинка; промпт: «Сверстай этот макет в Figma: <путь>. Сначала создай новую страницу «…» и верстай на ней».
- «Без скиллов» — сервер с `FIGMA_MCP_NO_SKILLS=1` (нет resources, prompts и instructions), скиллов в папке нет; «со скиллами» — скиллы в `.claude/skills` папки прогона.
- Балл — `lint_layout` (рубрика, часть A без A10, из 66) после правок T12–T15. Вызовы — вызовы инструментов figma-mcp-go; ошибки — неудачные вызовы и ответы с ошибкой.

| Вариант | `lint_layout` | Находки | Размер корня | Компоненты / инстансы в экране | Шрифт | Вызовов | Ошибок | Время | Эталон \| результат |
|---|---|---|---|---|---|---|---|---|---|
| без скиллов | **51** | repeated-not-component ×9 | 1280×1001 | 0 / 0 | Inter | 20 | 2 | 8 мин | [M1](assets/2026-11-25/M1.jpg) |
| со скиллами | **66** | — | 1280×1316 | 24 / 87 | Roboto | 26 | 1 | 17 мин | [M2](assets/2026-11-25/M2.jpg) |

Скиллы, загруженные в M2: `figma-layout`, `figma-components`, `figma-read`, `figma-plugin-api`.
