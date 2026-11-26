# Claude Sonnet 5.5 · landing-bank

- Харнес: Claude Code (`claude -p`); сервер figma-mcp-go из ветки `feature/layout-skills-4`.
- Эталон: `evals/layout/landing-bank/reference.png` (1280×4880), модели дана только картинка; промпт: «Сверстай этот макет в Figma: <путь>. Сначала создай новую страницу «…» и верстай на ней».
- «Без скиллов» — сервер с `FIGMA_MCP_NO_SKILLS=1` (нет resources, prompts и instructions), скиллов в папке нет; «со скиллами» — скиллы в `.claude/skills` папки прогона.
- Балл — `lint_layout` (рубрика, часть A без A10, из 66) после правок T12–T15. Вызовы — вызовы инструментов figma-mcp-go; ошибки — неудачные вызовы и ответы с ошибкой.

| Вариант | `lint_layout` | Находки | Размер корня | Компоненты / инстансы в экране | Шрифт | Вызовов | Ошибок | Время | Эталон \| результат |
|---|---|---|---|---|---|---|---|---|---|
| без скиллов | **47** | absolute-content ×2, repeated-not-component ×2 | 1280×4880 | 0 / 0 | IBM Plex Sans | 28 | 4 | 8 мин | [S5](assets/2026-11-25/S5.jpg) |
| со скиллами | **64** | absolute-content ×1 | 1280×4880 | 4 / 11 | IBM Plex Sans | 34 | 0 | 10 мин | [S6](assets/2026-11-25/S6.jpg) |

Скиллы, загруженные в S6: `figma-layout`, `figma-plugin-api`, `figma-components`.
