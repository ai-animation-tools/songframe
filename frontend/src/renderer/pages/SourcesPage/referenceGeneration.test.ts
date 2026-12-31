import type * as React from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { SourcesInput, SourcesView } from '@shared/types';
import { referenceImageTexts } from '@shared/texts/reference-images';
import { sourcesTexts } from '@shared/texts/sources';
import { deferred } from '../../testing/hookHarness';
import { ReferenceTargetChangedError } from '../../hooks/useImageGeneration';
import { sheetSources } from './helpers';
import { useSourcesForm } from './useSourcesForm';

const fixture = vi.hoisted(() => ({
  project: '/project-a',
  states: [] as unknown[],
  refs: [] as { current: unknown }[],
  stateIndex: 0,
  refIndex: 0,
  notify: vi.fn(),
  refresh: vi.fn(),
  describeError: (error: unknown) => (error instanceof Error ? error.message : String(error))
}));
vi.mock('react', async (original) => ({
  ...(await original<typeof React>()),
  useState: (initial: unknown) => {
    const index = fixture.stateIndex++;
    if (!(index in fixture.states)) fixture.states[index] = typeof initial === 'function' ? initial() : initial;
    return [
      fixture.states[index],
      (value: unknown) => {
        fixture.states[index] = typeof value === 'function' ? value(fixture.states[index]) : value;
      }
    ];
  },
  useRef: (initial: unknown) => fixture.refs[fixture.refIndex++] ?? (fixture.refs[fixture.refIndex - 1] = { current: initial }),
  useEffect: vi.fn(),
  useCallback: (value: unknown) => value,
  useMemo: (calculate: () => unknown) => calculate()
}));
vi.mock('../../state', () => ({
  useApp: () => ({ state: { current: fixture.project }, refresh: fixture.refresh, notify: fixture.notify, describeError: fixture.describeError })
}));

const sourceView: SourcesView = {
  manifest: {
    schema_version: 1,
    track: null,
    lyrics: null,
    idea: null,
    cover: null,
    updated_at: '2026-10-30',
    references: [{ id: 'hero', kind: 'character', name: 'Герой', short_name: '', description: 'Красная куртка', prompt: '', files: [] }]
  },
  lyricsText: '',
  ideaText: '',
  coverPath: null,
  referenceFilePaths: {},
  problems: [],
  pinnedReferences: {},
  entityKinds: { orphan: 'prop' },
  entityDescriptions: { orphan: 'Высокий синий указатель' }
};
const castView = vi.fn();
const api = { view: vi.fn(), save: vi.fn(), close: vi.fn() };
function RenderHook() {
  fixture.stateIndex = fixture.refIndex = 0;
  return useSourcesForm();
}
async function loaded() {
  await RenderHook().retry();
  return RenderHook();
}
function openGeneration(form: ReturnType<typeof RenderHook>) {
  form.referencesProps.onGenerate(form.referencesProps.refs[0].key);
  const props = RenderHook().referenceGenerationProps;
  if (!props) throw new Error('Не открылся диалог референса');
  return props;
}

beforeEach(() => {
  fixture.project = '/project-a';
  fixture.states = [];
  fixture.refs = [];
  vi.clearAllMocks();
  castView.mockResolvedValue({ cast: null, problems: [] });
  api.view.mockResolvedValue(sourceView);
  api.save.mockResolvedValue(undefined);
  api.close.mockResolvedValue(undefined);
  vi.stubGlobal('window', { api: { sources: { view: api.view, save: api.save }, cast: { view: castView }, referenceImages: { close: api.close } } });
});

describe('принятие изображения в форме исходников', () => {
  it('передаёт черновик идеи/песни и только существующие и загруженные изображения выбранного объекта', async () => {
    let form = await loaded();
    const key = form.referencesProps.refs[0].key;
    form.referencesProps.onUpdate(key, {
      prompt: 'Общий промпт',
      files: [
        { key: 100, existingPath: 'characters/hero.png', view: 'full', note: 'Красная куртка', prompt: 'Не добавлять промпт отдельного файла' },
        { key: 101, sourcePath: '/uploads/profile.jpg', view: 'other', note: 'Профиль', prompt: '' }
      ]
    });
    form.ideaProps.onChange('Несохранённая идея');
    form.lyricsProps.onChange('[Куплет 1]\nНесохранённая строка');
    form.referencesProps.onAdd();
    form = RenderHook();
    const props = openGeneration(form);
    expect(props.referenceInput).toEqual({
      images: [
        { path: '/project-a/source/characters/hero.png', label: 'В полный рост', note: 'Красная куртка' },
        { path: '/uploads/profile.jpg', label: 'Другое', note: 'Профиль' }
      ]
    });
    expect(props.referenceContextDrafts).toEqual({ idea: 'Несохранённая идея', lyrics: '[Куплет 1]\nНесохранённая строка' });
    expect(props.referenceDescription).toBe('Красная куртка');
    expect(props.initialPrompt).toBe('Создай изображение референса для музыкального клипа. Объект: Герой.');
    expect(props.initialPrompt).not.toContain('Общий промпт');
    expect(props.initialPrompt).not.toContain('Не добавлять промпт отдельного файла');
    expect(api.save).not.toHaveBeenCalled();
  });

  it('освобождает сессию перед повторным выбором и сохраняет оба оригинала вместе с формой', async () => {
    let form = await loaded();
    await openGeneration(form).onAccepted({ id: 'first', path: '/tmp/first.png', prompt: 'Красная куртка' });
    form = RenderHook();
    await openGeneration(form).onAccepted({ id: 'first', path: '/tmp/second.png', prompt: 'Вид сбоку' });
    form = RenderHook();
    expect(api.save).not.toHaveBeenCalled();
    expect(api.close.mock.calls).toEqual([['first'], ['first']]);
    expect(fixture.notify.mock.calls).toEqual([
      [sourcesTexts.referenceImageSelected, 'info'],
      [sourcesTexts.referenceImageSelected, 'info']
    ]);
    expect(form.referencesProps.refs[0].files.map(({ sourcePath, view, prompt }) => ({ sourcePath, view, prompt }))).toEqual([
      { sourcePath: '/tmp/first.png', view: 'full', prompt: 'Красная куртка' },
      { sourcePath: '/tmp/second.png', view: 'other', prompt: 'Вид сбоку' }
    ]);
    await form.save();
    expect(api.save).toHaveBeenCalledTimes(1);
    expect(api.save.mock.calls[0][0]).toBe('/project-a');
    expect(api.save.mock.calls[0][1].references[0].files).toEqual([
      { sourcePath: '/tmp/first.png', existingPath: undefined, view: 'full', note: '', prompt: 'Красная куртка' },
      { sourcePath: '/tmp/second.png', existingPath: undefined, view: 'other', note: '', prompt: 'Вид сбоку' }
    ]);
    expect(api.close.mock.calls).toEqual([['first'], ['first']]);
    expect(fixture.notify).toHaveBeenCalledTimes(3);
    expect(fixture.notify).toHaveBeenLastCalledWith(sourcesTexts.saved, 'success');
  });

  it('ждёт закрытия архива и позволяет повторить после отказа без дублирования файла', async () => {
    const form = openGeneration(await loaded());
    const candidate = { id: 'archive', path: '/tmp/side.png' };
    const closing = deferred<void>();
    api.close.mockReturnValueOnce(closing.promise);
    const accepting = form.onAccepted(candidate);
    expect(RenderHook().referencesProps.refs[0].files).toEqual([]);
    closing.reject(new Error('Ошибка архива'));
    await expect(accepting).rejects.toThrow('Ошибка архива');
    await form.onAccepted(candidate);
    expect(RenderHook().referencesProps.refs[0].files).toMatchObject([{ sourcePath: candidate.path }]);
    expect(api.save).not.toHaveBeenCalled();
  });

  it('сохраняет выбранный вид и черновик до успешного повтора записи', async () => {
    const form = await loaded();
    form.referencesProps.onAdd();
    RenderHook().referencesProps.onUpdate(RenderHook().referencesProps.refs[1].key, { id: 'guest', name: 'Гость' });
    const idea = 'Идея перед записью';
    form.ideaProps.onChange(idea);
    const candidate = { id: 'side', path: '/tmp/side.png', view: 'side' as const, prompt: '  Профиль\n' };
    await openGeneration(RenderHook()).onAccepted(candidate);
    const before = structuredClone(RenderHook().referencesProps.refs);
    expect(before[0].files).toMatchObject([{ sourcePath: candidate.path, view: candidate.view, prompt: candidate.prompt }]);
    expect(before[1].files).toEqual([]);
    const failure = new Error('Запись недоступна');
    api.save.mockRejectedValueOnce(failure);
    await RenderHook().save();
    expect(RenderHook().referencesProps.refs).toStrictEqual(before);
    expect(RenderHook().ideaProps.idea).toBe(idea);
    expect(RenderHook().dirty).toBe(true);
    expect(api.close).toHaveBeenCalledExactlyOnceWith(candidate.id);
    expect(api.view).toHaveBeenCalledTimes(1);
    expect(fixture.refresh).not.toHaveBeenCalled();
    expect(fixture.notify).toHaveBeenLastCalledWith(failure.message, 'error');
    expect(api.save).toHaveBeenCalledTimes(1);
    const input = structuredClone(api.save.mock.calls[0][1]) as SourcesInput;
    expect(input.references[0].files).toMatchObject([{ sourcePath: candidate.path, view: candidate.view, prompt: candidate.prompt }]);
    expect(input.references[1].files).toEqual([]);
    await RenderHook().save();
    expect(api.save).toHaveBeenCalledTimes(2);
    expect(api.save).toHaveBeenLastCalledWith('/project-a', input);
    expect(api.close).toHaveBeenCalledExactlyOnceWith(candidate.id);
    expect(fixture.notify).toHaveBeenLastCalledWith(sourcesTexts.saved, 'success');
  });

  it('отклоняет результат старого окна в B и после возврата в A без записи и захвата сессии', async () => {
    const old = openGeneration(await loaded());
    const result = { id: 'old', path: '/tmp/old.png', prompt: 'A' };
    const before = { ...result };
    const refs = structuredClone(RenderHook().referencesProps.refs);
    for (const project of ['/project-b', '/project-a']) {
      fixture.project = project;
      const form = RenderHook();
      if (project === '/project-b') expect(form.referenceGenerationProps).toBeNull();
      form.ideaProps.onChange(project);
      const accept = vi.fn(old.onAccepted);
      await expect(accept(result)).rejects.toThrow(ReferenceTargetChangedError);
      await expect(accept.mock.results[0].value).rejects.toHaveProperty('message', sourcesTexts.referenceTargetChanged);
      expect(result).toStrictEqual(before);
      expect(RenderHook().referencesProps.refs).toStrictEqual(refs);
      expect(RenderHook().ideaProps.idea).toBe(project);
      expect(api.view).toHaveBeenCalledTimes(1);
      expect(api.save).not.toHaveBeenCalled();
      expect(api.close).not.toHaveBeenCalled();
      expect(fixture.notify).not.toHaveBeenCalled();
      expect(fixture.refresh).not.toHaveBeenCalled();
    }
    // Утечка чужого идентификатора проявится лишь при закрытии сессий после следующего сохранения.
    const fresh = await loaded();
    expect(fresh.referenceGenerationProps).toBeNull();
    await openGeneration(fresh).onAccepted({ id: 'new', path: '/tmp/new.png', prompt: 'A' });
    await RenderHook().save();
    expect(api.save).toHaveBeenCalledTimes(1);
    expect(api.close).toHaveBeenCalledExactlyOnceWith('new');
  });

  it('поздняя ошибка загрузки A не скрывает уже открытый проект B', async () => {
    let reject!: (reason: Error) => void;
    api.view.mockImplementationOnce(
      () =>
        new Promise<SourcesView>((_resolve, fail) => {
          reject = fail;
        })
    );
    const loadingA = RenderHook().retry();
    fixture.project = '/project-b';
    await RenderHook().retry();
    reject(new Error('Ошибка проекта A'));
    await loadingA;
    expect(RenderHook().loadError).toBeNull();
    expect(RenderHook().view).toEqual(sourceView);
  });

  it('сохранение A после переключения не закрывает сессии нового проекта B', async () => {
    let finish!: () => void;
    api.save.mockReturnValueOnce(
      new Promise<void>((resolve) => {
        finish = resolve;
      })
    );
    const savingA = (await loaded()).save();
    fixture.project = '/project-b';
    await openGeneration(await loaded()).onAccepted({ id: 'session-b', path: '/tmp/b.png', prompt: 'B' });
    finish();
    await savingA;
    expect(api.close).toHaveBeenCalledExactlyOnceWith('session-b');
    expect(RenderHook().referencesProps.refs[0].files[0].sourcePath).toBe('/tmp/b.png');
  });
});

describe('проверка удаления до изменения формы', () => {
  async function withFiles() {
    const form = await loaded();
    const key = form.referencesProps.refs[0].key;
    form.referencesProps.onUpdate(key, {
      files: [
        { key: 501, existingPath: 'characters/hero.png', view: 'front', note: '', prompt: '' },
        { key: 502, sourcePath: '/uploads/new.png', view: 'side', note: '', prompt: '' }
      ]
    });
    const idea = 'Несохранённая идея';
    form.ideaProps.onChange(idea);
    const current = RenderHook();
    // Отдельный снимок поймает и изменение массива на месте, пока кастинг проверяет удаление.
    const before = structuredClone(current.referencesProps.refs);
    function expectRefusal(message: string) {
      const after = RenderHook();
      expect(after.referencesProps.refs).toStrictEqual(before);
      expect(after.referencesProps.removalProblems[key]).toBe(message);
      expect(after.referencesProps.removalPending).toEqual([]);
      expect(after.ideaProps.idea).toBe(idea);
      expect(after.dirty).toBe(true);
      expect(fixture.notify).toHaveBeenLastCalledWith(message, 'warning');
      expect(api.save).not.toHaveBeenCalled();
      expect(api.view).toHaveBeenCalledTimes(1);
    }
    return { key, form: current, before, expectRefusal };
  }
  it.each(['file', 'reference'])('не удаляет используемое изображение или весь референс (%s), сохраняя черновики', async (target) => {
    const { key, form, expectRefusal } = await withFiles();
    const owner = { name: 'Олег', images: ['characters/hero.png'] };
    const other = { name: 'Ирина', images: ['characters/other.png'] };
    castView.mockResolvedValue({ cast: { entities: [other, owner] }, problems: [] });
    if (target === 'file') await form.referencesProps.onRemoveFile(key, 501);
    else await form.referencesProps.onRemove(key);
    expect(castView).toHaveBeenCalledExactlyOnceWith(fixture.project);
    const usedBy = sourcesTexts.referenceRemovalUsedBy({ names: owner.name });
    expect(usedBy).toContain(owner.name);
    expectRefusal(`${referenceImageTexts.imageInUse} ${usedBy}`);
  });
  it.each(['read', 'damaged'])('при отказе проверки кастинга (%s) оставляет файл, новый убирает без чтения', async (reason) => {
    const { key, form, before, expectRefusal } = await withFiles();
    const failure = new Error(reason === 'read' ? 'Нет доступа' : 'Файл повреждён');
    if (reason === 'read') castView.mockRejectedValueOnce(failure);
    else castView.mockResolvedValueOnce({ cast: null, problems: [failure.message] });
    await form.referencesProps.onRemoveFile(key, 501);
    expectRefusal(`${sourcesTexts.referenceRemovalCheckFailed} ${failure.message}`);
    await RenderHook().referencesProps.onRemoveFile(key, 502);
    expect(RenderHook().referencesProps.refs[0].files).toStrictEqual([before[0].files[0]]);
    expect(castView).toHaveBeenCalledExactlyOnceWith(fixture.project);
    expect(api.save).not.toHaveBeenCalled();
  });
  it('проверяет свежее использование при повторе и сохраняет соседнюю правку во время чтения', async () => {
    const { key, form, before } = await withFiles();
    const free = { cast: { entities: [] }, problems: [] };
    const check = deferred<typeof free>();
    castView.mockRejectedValueOnce(new Error('Нет доступа')).mockReturnValueOnce(check.promise);
    await form.referencesProps.onRemoveFile(key, 501);
    const retry = RenderHook().referencesProps;
    expect(retry.removalProblems[key]).toBeTruthy();
    const removing = retry.onRemoveFile(key, 501);
    const updatedIdea = 'Идея изменена во время проверки';
    form.ideaProps.onChange(updatedIdea);
    const pending = RenderHook().referencesProps;
    expect(pending.removalPending).toEqual([key]);
    expect(pending.refs).toStrictEqual(before);
    const duplicate = pending.onRemove(key);
    expect(castView).toHaveBeenCalledTimes(2);
    check.resolve(free);
    await Promise.all([removing, duplicate]);
    const after = RenderHook();
    expect(after.referencesProps.refs[0].files).toStrictEqual([before[0].files[1]]);
    expect(after.referencesProps.removalPending).toEqual([]);
    expect(after.referencesProps.removalProblems[key]).toBeUndefined();
    expect(after.ideaProps.idea).toBe(updatedIdea);
    expect(api.save).not.toHaveBeenCalled();
  });
});

/** Первый референс наследует внешность, но явный ввод и очистка имеют приоритет. */
describe('описание первого референса', () => {
  // Подставной отказ оставляет черновик открытым и позволяет проверить следующий явный ввод.
  const submitted = async (): Promise<SourcesInput> => {
    api.save.mockRejectedValueOnce(new Error('Подставной отказ записи'));
    await RenderHook().save();
    return api.save.mock.calls.at(-1)![1] as SourcesInput;
  };
  it('показывает внешность по коду и отличает нетронутый текст от очистки', async () => {
    let form = await loaded();
    form.referencesProps.onAdd();
    form = RenderHook();
    const key = form.referencesProps.refs.at(-1)!.key;
    form.referencesProps.onUpdate(key, { id: 'orphan' });
    form = RenderHook();
    expect(form.referencesProps.refs.at(-1)).toMatchObject({ description: 'Высокий синий указатель', kind: 'prop' });
    expect((await submitted()).references.at(-1)?.description).toBeUndefined();
    form.referencesProps.onUpdate(key, { description: '' });
    form = RenderHook();
    expect((await submitted()).references.at(-1)?.description).toBe('');
    form.referencesProps.onUpdate(key, { id: 'other' });
    expect(RenderHook().referencesProps.refs.at(-1)?.description).toBe('');
  });
  it('смена кода заменяет только нетронутую подсказку и сохраняет ручной текст', async () => {
    let form = await loaded();
    form.referencesProps.onAdd();
    form = RenderHook();
    const key = form.referencesProps.refs.at(-1)!.key;
    form.referencesProps.onUpdate(key, { id: 'orphan' });
    RenderHook().referencesProps.onUpdate(key, { id: 'other' });
    expect(RenderHook().referencesProps.refs.at(-1)?.description).toBe('');
    RenderHook().referencesProps.onUpdate(key, { description: 'Свой текст' });
    RenderHook().referencesProps.onUpdate(key, { id: 'orphan' });
    expect((await submitted()).references.at(-1)?.description).toBe('Свой текст');
  });
});

/** Картинка из трека — только предпросмотр; её показ не делает форму изменённой. */
describe('обложка из трека', () => {
  it('показывает встроенную картинку без удаления и записи проекта', async () => {
    api.view.mockResolvedValue({ ...sourceView, trackCoverDataUrl: 'data:image/png;base64,embedded' });
    const form = await loaded();
    expect(form.coverProps.coverSrc).toBe('data:image/png;base64,embedded');
    expect(form.coverProps.onRemove).toBeNull();
    expect(form.dirty).toBe(false);
    expect(api.save).not.toHaveBeenCalled();
  });
  it('выбранная вручную картинка имеет приоритет, отмена выбора возвращает картинку трека', async () => {
    vi.stubGlobal('window', { api: { ...window.api, shell: { fileUrl: String } } });
    api.view.mockResolvedValue({ ...sourceView, trackCoverDataUrl: 'data:image/png;base64,embedded' });
    const form = await loaded();
    form.coverProps.onDrop(['/uploads/cover.png']);
    expect(RenderHook().coverProps.coverSrc).toBe('/uploads/cover.png');
    expect(RenderHook().coverProps.useTrackCover).toBe(true);
    RenderHook().coverProps.onRemove?.();
    expect(RenderHook().coverProps.coverSrc).toBe('data:image/png;base64,embedded');
    expect(RenderHook().dirty).toBe(false);
  });
});

describe('повторное чтение промпта изображения', () => {
  // При загрузке потерян только текст второго файла. Соседний промпт не должен заменяться при повторе.
  async function failedRead() {
    const path = 'heroes/side.md';
    const first = new Error('missing');
    const readText = vi.fn().mockResolvedValueOnce('front').mockRejectedValueOnce(first);
    vi.stubGlobal('window', { api: { ...window.api, shell: { readText } } });
    const manifest = sourceView.manifest!;
    const file = { bytes: 1, sha256: '', note: '' };
    api.view.mockResolvedValueOnce({
      ...sourceView,
      manifest: {
        ...manifest,
        references: [
          {
            ...manifest.references[0],
            files: [
              { ...file, path: 'heroes/front.png', view: 'front', prompt: 'heroes/front.md' },
              { ...file, path: 'heroes/side.png', view: 'side', prompt: path }
            ]
          }
        ]
      }
    } satisfies SourcesView);
    const form = await loaded();
    const ref = form.referencesProps.refs[0];
    const [front, side] = ref.files;
    expect(front.prompt).toBe('front');
    expect(side.promptError).toEqual({ path, message: first.message });
    expect(form.hasPromptErrors).toBe(true);
    readText.mockClear();
    const retry = () => RenderHook().referencesProps.onRetryFilePrompt(ref.key, side.key);
    return { readText, retry, ref, front: structuredClone(front), side, path };
  }

  it('при повторном отказе блокирует запись, после чтения сохраняет оба промпта', async () => {
    const { readText, retry, front, path } = await failedRead();
    const failure = new Error('unreadable');
    const prompt = 'Профиль\n';
    readText.mockRejectedValueOnce(failure).mockResolvedValueOnce(prompt);
    await retry();
    const failed = RenderHook();
    expect(failed.referencesProps.refs[0].files[1].promptError).toEqual({ path, message: failure.message });
    expect(failed.hasPromptErrors).toBe(true);
    await failed.save();
    expect(fixture.notify).toHaveBeenLastCalledWith(sourcesTexts.promptReadSaveBlocked, 'warning');
    expect(api.save).not.toHaveBeenCalled();
    expect(api.view).toHaveBeenCalledTimes(1);

    await retry();
    const restored = RenderHook();
    expect(restored.hasPromptErrors).toBe(false);
    expect(restored.referencesProps.refs[0].files[0]).toStrictEqual(front);
    expect(restored.referencesProps.refs[0].files[1].prompt).toBe(prompt);
    await retry();
    const target = fixture.project + '/source/' + path;
    expect(readText.mock.calls).toEqual([[target], [target]]);
    expect(api.save).not.toHaveBeenCalled();
    await restored.save();
    expect(api.save).toHaveBeenCalledTimes(1);
    const input: SourcesInput = api.save.mock.calls[0][1];
    expect(input.references[0].files).toMatchObject([{ prompt: front.prompt }, { prompt }]);
  });

  it.each(['success', 'failure'])('сохраняет ручную правку при позднем ответе чтения (%s)', async (result) => {
    const { readText, retry, ref, front, side, path } = await failedRead();
    const pending = deferred<string>();
    readText.mockReturnValueOnce(pending.promise);
    const request = retry();
    const prompt = 'Ручная правка';
    RenderHook().referencesProps.onUpdateFile(ref.key, side.key, { prompt });
    if (result === 'success') pending.resolve('old');
    else pending.reject(new Error('missing'));
    await request;
    const edited = RenderHook();
    expect(edited.referencesProps.refs[0].files).toStrictEqual([front, { ...side, prompt, promptError: undefined }]);
    expect(edited.hasPromptErrors).toBe(false);
    expect(edited.dirty).toBe(true);
    expect(readText).toHaveBeenCalledExactlyOnceWith(fixture.project + '/source/' + path);
    expect(api.save).not.toHaveBeenCalled();
  });
});

describe('импорт текста в форме исходников', () => {
  it('сохраняет правки в своём поле и учитывает последний импорт другого', async () => {
    const form = await loaded();
    const first = deferred<string>(),
      second = deferred<string>();
    const readText = vi.fn().mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise).mockResolvedValueOnce('Второй файл');
    vi.stubGlobal('window', { api: { ...window.api, shell: { readText } } });
    const lyrics = form.lyricsProps.onDrop(['слова.txt']);
    const idea = form.ideaProps.onDrop(['идея.txt']);
    form.lyricsProps.onChange('Мои слова');
    await form.ideaProps.onDrop(['другая.txt']);
    first.resolve('Старые слова');
    second.resolve('Старая идея');
    await Promise.all([lyrics, idea]);
    expect(RenderHook().lyricsProps.lyrics).toBe('Мои слова');
    expect(RenderHook().ideaProps.idea).toBe('Второй файл');
  });
  it('не применяет выбор из прежнего проекта и результат после сохранения', async () => {
    const form = await loaded();
    const pick = deferred<string[]>(),
      file = deferred<string>();
    const readText = vi.fn().mockReturnValue(file.promise);
    vi.stubGlobal('window', { api: { ...window.api, shell: { readText }, dialog: { pickFiles: () => pick.promise } } });
    const picking = form.ideaProps.onPick();
    fixture.project = '/other';
    RenderHook();
    fixture.project = '/project-a';
    const current = RenderHook();
    pick.resolve(['первый.txt']);
    await picking;
    expect(readText).not.toHaveBeenCalled();
    const pending = current.ideaProps.onDrop(['второй.txt']);
    await current.save();
    file.resolve('Не применять');
    await pending;
    expect(RenderHook().ideaProps.idea).toBe(sourceView.ideaText);
  });
});

describe('лист и вырезы в форме исходников', () => {
  it('передаёт в редактор сохранённые и новые файлы разных карточек, добавляет только выбранные результаты', async () => {
    let form = await loaded();
    const key = form.referencesProps.refs[0].key;
    form.referencesProps.onUpdate(key, { files: [{ key: 4, existingPath: 'characters/hero.png', view: 'front', note: 'В плаще', prompt: 'Старый текст' }] });
    form.ideaProps.onChange('Идея в работе');
    form.referencesProps.onAdd();
    form = RenderHook();
    const newKey = form.referencesProps.refs[1].key;
    form.referencesProps.onDropFiles(newKey, ['/внешние/hero.png']);
    form = RenderHook();
    expect(sheetSources(form.referencesProps.refs).map((file) => file.path)).toEqual(['source/characters/hero.png', '/внешние/hero.png']);
    const [existing, added] = form.referencesProps.refs;
    expect(sheetSources([existing, added, { ...added, key: added.key + 1, name: 'Вторая карточка' }])).toHaveLength(2);
    const crops = ['/экспорт/1/вид.png', '/экспорт/3/вид.png'];
    form.addSheetImages(key, ['/экспорт/лист.png'], 'sheet');
    form.addSheetImages(key, crops, 'crops');
    form = RenderHook();
    expect(api.save).not.toHaveBeenCalled();
    expect(form.ideaProps.idea).toBe('Идея в работе');
    expect(form.referencesProps.refs[1].files).toHaveLength(1);
    expect(form.referencesProps.refs[0].files).toMatchObject([
      { existingPath: 'characters/hero.png', view: 'front', note: 'В плаще', prompt: 'Старый текст' },
      { sourcePath: '/экспорт/лист.png', view: 'sheet' },
      { sourcePath: crops[0], view: 'other' },
      { sourcePath: crops[1], view: 'other' }
    ]);
    await form.save();
    const saved: SourcesInput = api.save.mock.calls[0][1];
    expect(saved.references[0].id).toBe('hero');
    expect(saved.references[0].files.map((file) => file.existingPath ?? file.sourcePath)).toEqual(['characters/hero.png', '/экспорт/лист.png', ...crops]);
  });
  it('первая карточка создаётся только при добавлении, принимает тип и внешность по коду кастинга', async () => {
    api.view.mockResolvedValue({ ...sourceView, manifest: null });
    let form = await loaded();
    form.addSheetImages(null, [], 'sheet');
    expect(RenderHook().referencesProps.refs).toHaveLength(0);
    form.addSheetImages(null, ['/экспорт/лист.png'], 'sheet');
    form = RenderHook();
    form.referencesProps.onUpdate(form.referencesProps.refs[0].key, { id: 'orphan' });
    expect(RenderHook().referencesProps.refs).toMatchObject([
      { id: 'orphan', kind: 'prop', description: 'Высокий синий указатель', files: [{ view: 'sheet' }] }
    ]);
    expect(api.save).not.toHaveBeenCalled();
  });
});
