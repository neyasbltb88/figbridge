# Kimi for Coding (`kimi-code-plan-global/kimi-for-coding`) · dashboard

- Харнес: OpenCode 2.2.2 (`opencode run`); сервер figma-mcp-go из ветки `feature/layout-skills-4`.
- Эталон: `evals/layout/dashboard/reference.png` (1440×1158), модели дана только картинка; промпт: «Сверстай этот макет в Figma: <путь>. Сначала создай новую страницу «…» и верстай на ней».
- «Без скиллов» — сервер с `FIGMA_MCP_NO_SKILLS=1` (нет resources, prompts и instructions), скиллов в папке нет; «со скиллами» — скиллы в `.claude/skills` папки прогона.
- Балл — `lint_layout` (рубрика, часть A без A10, из 66) после правок T12–T15. Вызовы — вызовы инструментов figma-mcp-go; ошибки — неудачные вызовы и ответы с ошибкой.

| Вариант | `lint_layout` | Находки | Размер корня | Компоненты / инстансы в экране | Шрифт | Вызовов | Ошибок | Время | Эталон \| результат |
|---|---|---|---|---|---|---|---|---|---|
| без скиллов | **51** | image-placeholder ×4, repeated-not-component ×7 | 1440×1130 | 0 / 0 | Inter | 18 | 2 | 6 мин | [M3](assets/2026-11-25/M3.jpg) |
| со скиллами | **66** | — | 1440×1158 | 0 / 47 | Inter | 28 | 1 | 14 мин | [M4](assets/2026-11-25/M4.jpg) |

Скиллы, загруженные в M4: `figma-layout`, `figma-plugin-api`, `figma-read`, `figma-components`.
