import { describe, expect, it } from 'vitest';
import type { ScenarioView, ScenesFile } from '@shared/types';
import { scenarioTexts } from '@shared/texts/scenario';
import { scenesSavedView } from './workflowDrafts';

const scenes = (visual_direction: string, logline = ''): ScenesFile => ({
  schema_version: 1,
  fps: 30,
  audio: { path: 'source/song.mp3', end_seconds: '10' },
  references: {},
  visual_direction,
  logline,
  sequences: [],
  scenes: []
});
const view = (logline: string, direction: string): ScenarioView => ({
  previousFolders: [],
  cast: null,
  scenes: scenes(direction, logline),
  timing: null,
  lyrics: [],
  duration: 10,
  trackPath: null,
  problems: [],
  referencesStale: false
});

/** Запись сценария обновляет карту references в Go: предупреждение о расхождении с кастингом больше не верно. */
describe('scenesSavedView', () => {
  it.each([true, false])('сохраняет порядок, повторы и совпадающий текст при referencesStale=%s', (referencesStale) => {
    const problems = [scenarioTexts.main.referencesRefresh, 'Другое.', scenarioTexts.main.referencesRefresh];
    const current = { ...view('логлайн', 'старые сцены'), referencesStale, problems: [...problems] };
    const saved = scenes('сохранённые сцены');
    expect(scenesSavedView(current, saved)).toEqual({ ...current, scenes: saved, referencesStale: false, problems });
  });

  it('не создаёт вид, если страницу уже закрыли', () => {
    const saved = scenes('сохранённые сцены');
    expect(scenesSavedView(null, saved)).toBeNull();
  });
});
