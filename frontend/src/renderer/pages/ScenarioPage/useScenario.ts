import { scenarioTexts } from '@shared/texts/scenario';
import { useCallback, useEffect, useMemo, useRef, useState, type SetStateAction } from 'react';
import { useSearchParams } from 'react-router-dom';
import type { CastProperty, PreviousFolder, ScenarioSaveImpact, ScenarioView, ScenesFile, ScenesSaveMode, TreatmentSequence } from '@shared/types';
import { DEFAULT_FPS, FRAME_RATES } from '@shared/video';
import type { ScenarioPass } from '@shared/scenario-workflow';
import { useApp } from '../../state';
import { KEEP_NOTHING_REASON, type ScenarioBrief, type ScenarioDraft, type ScenesSaveRequest, type ShotReveal, type OpenShotState } from './types';
import { publishDraft, scenarioBackup, scenesSavedView, type ScenarioBackup } from './workflowDrafts';
import { requestedShot } from './shotNavigation';
import { partsFromSections, patchTreatmentPart } from './treatmentParts';
import { SHOT_PARAM } from '../../components/shotRoutes';
import { useDraftBackup } from '../../hooks/useDraftBackup';

/** Загружает сценарий — логлайн, части и планы одним черновиком; проверка следует текущему черновику. */
export function useScenario() {
  const { state, status, refresh, notify, describeError } = useApp();
  const project = state?.current ?? '';
  const activeProject = useRef(project);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [view, setView] = useState<ScenarioView | null>(null);
  const [scenes, setScenes] = useState<ScenesFile | null>(null);
  const [folders, setFolders] = useState<PreviousFolder[]>([]);
  const [selected, setSelected] = useState<string | null>(null);
  // Проблемы текущего черновика: части (стык, длительность, коды) и, если они есть, планы. Сценарий из одних
  // частей сохраняется и с проблемами частей, сценарий с планами — только без проблем.
  const [problems, setProblems] = useState<string[]>([]);
  const [brief, setBrief] = useState<ScenarioBrief>(null);
  const [busy, setBusy] = useState(false);
  // Последний расчёт затронутых планов для текущего черновика: по нему заранее блокируется «Сохранить без производства».
  const [impact, setImpact] = useState<ScenarioSaveImpact | null>(null);
  const [saveRequest, setSaveRequest] = useState<ScenesSaveRequest | null>(null);
  // Продолжение проверки/прохода ждёт именно записи, а не открытия окна последствий.
  // Отмена и смена проекта завершают ожидание отказом, сохраняя черновик редактора.
  const workflowSave = useRef<((saved: boolean) => void) | null>(null);
  const [params] = useSearchParams();
  const shotParam = params.get(SHOT_PARAM);
  // План, к которому после перехода с другой страницы или по источнику значения врезки нужно прокрутить реестр; сбрасывается после прокрутки.
  const [revealShot, setRevealShot] = useState<ShotReveal | null>(null);
  const clearReveal = useCallback(() => setRevealShot(null), []);

  useEffect(() => {
    activeProject.current = project;
    setSaveRequest(null);
    return () => {
      activeProject.current = '';
      workflowSave.current?.(false);
      workflowSave.current = null;
    };
  }, [project]);

  const load = useCallback(async () => {
    setLoadError(null);
    const next = await window.api.scenario.view(project);
    if (activeProject.current !== project) return;
    setView(next);
    setFolders(next.previousFolders);
    setScenes(next.scenes ? JSON.parse(JSON.stringify(next.scenes)) : null);
    setSelected((current) => current ?? next.scenes?.scenes[0]?.id ?? null);
  }, [project]);

  useEffect(() => {
    load().catch((error) => setLoadError(describeError(error)));
  }, [load, notify, describeError]);

  // Сохранённая основа и явный отказ от черновика заново закрывают принятые планы во всех редакторах.
  const [discardRevision, setDiscardRevision] = useState(0);
  const editorResetKey = useMemo(() => ({ scenes: view?.scenes, discardRevision }), [view?.scenes, discardRevision]);

  // Ошибка строки числового поля — тоже несохранённый ввод, хотя числовой документ ещё прежний.
  const [invalidNumbers, setInvalidNumbers] = useState<Set<string>>(() => new Set());
  const numberInputsValid = invalidNumbers.size === 0;
  const setNumberValidity = useCallback((key: string, valid: boolean): void => {
    setInvalidNumbers((current) => {
      if (current.has(key) === !valid) return current;
      const next = new Set(current);
      if (valid) next.delete(key);
      else next.add(key);
      return next;
    });
  }, []);
  const documentChanged = JSON.stringify(scenes) !== JSON.stringify(view?.scenes ?? null);
  const foldersChanged = JSON.stringify(folders) !== JSON.stringify(view?.previousFolders ?? []);
  const foldersOnly = foldersChanged && !documentChanged;
  const scenesDirty = !numberInputsValid || documentChanged || foldersChanged;
  const changedFolders = foldersChanged ? folders : undefined;
  const foldersRef = useRef(folders);
  foldersRef.current = folders;

  // Выбор в списке, шкале, отчёте и ссылке использует одну защиту. Ошибочная граница живёт в поле
  // текущего плана: переход не должен размонтировать её и тем самым разрешить запись прежнего числа.
  const selectionState = useRef({ selected, invalidNumbers, notify });
  selectionState.current = { selected, invalidNumbers, notify };
  const selectShot = useCallback((action: SetStateAction<string | null>): boolean => {
    const current = selectionState.current;
    const next = typeof action === 'function' ? action(current.selected) : action;
    if (next !== current.selected && current.selected && current.invalidNumbers.has(`${current.selected}:boundary`)) {
      current.notify(scenarioTexts.shot.fixBoundaryBeforeSwitch, 'warning');
      return false;
    }
    setSelected(next);
    return true;
  }, []);

  // Несохранённые правки сценария (и расстановка точки съёмки в нём) страхуются временным файлом вне клипа.
  const savedBackup = useMemo(() => scenarioBackup(view?.scenes ?? null, view?.previousFolders ?? [], !!view?.previousFolders.length), [view]);
  const backup = useMemo(
    () => scenarioBackup(foldersOnly ? null : scenes, folders, foldersChanged || folders.length > 0),
    [scenes, folders, foldersOnly, foldersChanged]
  );
  const draftBackup = useDraftBackup<ScenarioBackup>({
    project,
    kind: 'scenes',
    ready: view !== null,
    saved: savedBackup,
    draft: backup,
    dirty: scenesDirty,
    onRestore: (snapshot) => {
      const combined = snapshot && !('scenes' in snapshot);
      const document = combined ? (snapshot.document ?? view?.scenes ?? null) : snapshot;
      setFolders(combined ? snapshot.folders : (view?.previousFolders ?? []));
      setScenes(document);
      setSelected((current) => (document?.scenes.some((shot) => shot.id === current) ? current : (document?.scenes[0]?.id ?? null)));
    },
    onError: (message) => notify(message, 'warning')
  });

  // Переход с ?shot= (с «Производства», «Сцен» или по ссылке на открытой странице) только выбирает план в черновике:
  // реестр не перечитывается, поэтому правки других планов остаются. Отсутствующий план оставляет обычный выбор.
  const scenesRef = useRef(scenes);
  scenesRef.current = scenes;
  const scenesReady = scenes !== null;
  useEffect(() => {
    const shot = requestedShot(scenesRef.current, shotParam);
    if (!shot) return;
    if (selectShot(shot)) setRevealShot({ shot, target: 'shot' });
  }, [shotParam, scenesReady, selectShot]);

  // Переход из отчёта проверки сценария: выбрать план в черновике и прокрутить к его постановке.
  const openShot = useCallback(
    (shot: string) => {
      if (!requestedShot(scenesRef.current, shot)) return;
      if (selectShot(shot)) setRevealShot({ shot, target: 'shot' });
    },
    [selectShot]
  );

  // Источник значения врезки: выбрать план в черновике (правки других планов остаются) и прокрутить к его блоку состояния.
  const openShotState = useCallback<OpenShotState>(
    (shot, entity, phase) => {
      if (!requestedShot(scenesRef.current, shot)) return;
      if (selectShot(shot)) setRevealShot({ shot, target: 'state', entity, phase });
    },
    [selectShot]
  );

  // Проверка, врезка и затронутые планы пересчитываются по текущему черновику сценария, не по файлу.
  useEffect(() => {
    if (!scenes) {
      setProblems([]);
      return;
    }
    let cancelled = false;
    const handle = setTimeout(() => {
      window.api.scenario
        .validateScenes(project, scenes)
        .then((next) => {
          if (!cancelled) setProblems(next);
        })
        .catch((error: unknown) => {
          if (!cancelled) setProblems([describeError(error)]);
        });
      // Без правок сохранять нечего; ошибка расчёта не блокирует кнопку: перед диалогом расчёт повторяется.
      if (documentChanged)
        window.api.scenario
          .saveImpact(project, scenes, changedFolders)
          .then((value) => {
            if (!cancelled) setImpact(value);
          })
          .catch(() => {
            if (!cancelled) setImpact(null);
          });
      if (selected && scenes.scenes.some((s) => s.id === selected)) {
        Promise.all([window.api.scenario.brief(project, scenes, selected, 'before'), window.api.scenario.brief(project, scenes, selected, 'after')])
          .then(([before, after]) => {
            if (!cancelled) setBrief({ before, after });
          })
          .catch(() => {
            if (!cancelled) setBrief(null);
          });
      }
    }, 350);
    return () => {
      cancelled = true;
      clearTimeout(handle);
    };
  }, [scenes, selected, project, documentChanged, changedFolders, describeError]);

  const cast = view?.cast ?? null;
  const entityOptions = useMemo(() => (cast?.entities ?? []).map((e) => ({ id: e.id, label: e.name, images: e.images.length > 0, kind: e.kind })), [cast]);
  // Без кастинга самостоятельный реестр знает только собственную карту.
  const referenceOptions = cast
    ? entityOptions.filter((e) => e.kind !== 'world')
    : Object.entries(scenes?.references ?? {}).map(([id, ref]) => ({ id, label: ref.name }));
  const propertiesOf = (entityId: string): CastProperty[] => {
    const entity = cast?.entities.find((e) => e.id === entityId);
    return entity ? (cast?.properties[entity.kind] ?? []) : [];
  };
  const duration = view?.duration ?? 0;
  // Есть ли у сценария планы: без них проблемы частей не мешают сохранению черновика.
  const hasShots = !!scenes?.scenes.length;
  // Каркас планов нужен агенту для подробного сценария: без разметки и кастинга с изображениями его не создать.
  const scenesInputProblem = !view?.timing?.lines?.length
    ? scenarioTexts.prerequisites.timing
    : !cast
      ? scenarioTexts.prerequisites.cast
      : !entityOptions.some((e) => e.images)
        ? scenarioTexts.prerequisites.reference
        : null;
  // После публикации прохода черновик заменяется записанным сценарием: перед запуском правки сохранены или отменены.
  const acceptWorkflowUpdate = async (_pass: ScenarioPass): Promise<void> => {
    const next = await window.api.scenario.view(project);
    if (activeProject.current !== project) return;
    setView(next);
    setFolders(next.previousFolders);
    setScenes(structuredClone(next.scenes));
    setSelected((current) => (next.scenes?.scenes.some((shot) => shot.id === current) ? current : (next.scenes?.scenes[0]?.id ?? null)));
    await refresh();
  };

  // Диалог согласует черновик до чтения агентного контекста; ошибка сохранения отменяет запуск.
  const resolveWorkflowDrafts = async (action: 'save' | 'discard'): Promise<boolean> => {
    if (action === 'discard') {
      setInvalidNumbers(new Set());
      setDiscardRevision((current) => current + 1);
      setScenes(structuredClone(view?.scenes ?? null));
      setFolders(view?.previousFolders ?? []);
      return true;
    }
    if (!numberInputsValid) {
      notify(scenarioTexts.toolbar.fixNumberInput, 'warning');
      return false;
    }
    if (scenesDirty) return requestScenesSave('production', true);
    return activeProject.current === project;
  };

  // У новой строки ключ появляется до первого сохранения. После переноса
  // проекта меняется лишь локальная привязка той же части истории.
  const pickPreviousFolder = async (id?: string): Promise<void> => {
    setBusy(true);
    try {
      const path = await window.api.dialog.pickFolder({ title: scenarioTexts.previous.pick });
      if (!path || activeProject.current !== project) return;
      if (id) {
        setFolders((current) => current.map((row) => (row.part.id === id ? { ...row, path } : row)));
      } else {
        const part = { id: crypto.randomUUID(), title: '' };
        setFolders((current) => [...current, { part, path }]);
      }
    } catch (error) {
      notify(describeError(error), 'error');
    } finally {
      setBusy(false);
    }
  };

  // Пустой сценарий для ручного заполнения: только части, планы появятся вторым проходом агента.
  const emptyScenario = (): ScenesFile => ({
    schema_version: 1,
    fps: FRAME_RATES.find((rate) => rate === status?.fps) ?? DEFAULT_FPS,
    logline: '',
    sequences: [],
    scenes: []
  });
  const createScenario = (): void => setScenes(emptyScenario());
  // Части строятся встык по музыкальной карте; логлайн, общие правила и планы сценария остаются. Без сценария
  // создаётся новый черновик из одних частей.
  const partsFromTiming = (): void => {
    if (!view?.timing) return;
    setScenes({ ...(scenes ?? emptyScenario()), sequences: partsFromSections(view.timing.sections, view.duration) });
  };
  const updatePart = (index: number, patch: Partial<TreatmentSequence>): void =>
    setScenes((current) => current && { ...current, sequences: patchTreatmentPart(current.sequences, index, patch) });

  // Записывает черновик и версию производства, по которым показан список затронутых планов. keep — принятые планы, которые
  // остаются принятыми при обычном сохранении (выбор «Оставить принятым» в окне подтверждения).
  const writeScenes = async (draft: ScenarioDraft, mode: ScenesSaveMode, keep: string[], productionVersion: string): Promise<boolean> => {
    const saved = await publishDraft(project, draft, mode, keep, productionVersion);
    const savedFolders = draft.foldersChanged ? draft.folders.map(({ path }, index) => ({ part: saved.story!.previousParts![index], path })) : draft.folders;
    // Проблемы записанного сценария нужны сразу: фоновая проверка черновика могла ещё не закончиться.
    const found =
      draft.foldersOnly || saved.scenes.length
        ? []
        : await window.api.scenario.validateScenes(project, saved).catch((error: unknown) => [describeError(error)]);
    if (activeProject.current !== project) return false;
    // Обновляем основу страховки, но не стираем правки, поступившие после снимка для Save/диалога.
    setFolders((current) => (current === draft.folders ? savedFolders : current));
    setScenes((current) => {
      if (current === draft.scenes) return saved;
      // Поздняя правка камеры не должна вернуть прежний список при следующей записи.
      return current && draft.foldersChanged ? { ...current, story: saved.story } : current;
    });
    setView((current) => scenesSavedView(current, saved, savedFolders, draft.foldersOnly));
    setImpact(null);
    await refresh();
    // Черновик частей с проблемами записан: это не ошибка, список остаётся над частями.
    if (found.length) notify(scenarioTexts.notice.treatmentSavedDraft, 'info');
    else notify(mode === 'keep' ? scenarioTexts.notice.scenesSavedKeep : scenarioTexts.notice.scenesSaved, 'success');
    // После refresh редактор уже мог принять нормализованный ответ saved. Только третий снимок означает
    // позднюю правку: она остаётся в страховке и требует отдельного решения перед продолжением.
    return (
      activeProject.current === project &&
      (scenesRef.current === draft.scenes || scenesRef.current === saved) &&
      (foldersRef.current === draft.folders || foldersRef.current === savedFolders)
    );
  };

  // Перед записью расчёт повторяется. Обычная кнопка заканчивает обработку открытием окна;
  // проверка, утверждение и проход ждут подтверждённой записи того же снимка и версии производства.
  const requestScenesSave = async (mode: ScenesSaveMode, waitForConfirmation = false): Promise<boolean> => {
    // Любой вход сохранения, включая продолжение агентного действия, проверяет видимый числовой ввод.
    if (!numberInputsValid) {
      notify(scenarioTexts.toolbar.fixNumberInput, 'warning');
      return false;
    }
    setBusy(true);
    try {
      if (foldersOnly) return mode === 'production' && (await writeScenes({ scenes, folders, foldersChanged: true, foldersOnly }, mode, [], ''));
      if (!scenes) return false;
      const draft: ScenarioDraft = { scenes, folders, foldersChanged, foldersOnly };
      const value = await window.api.scenario.saveImpact(project, scenes, changedFolders);
      if (activeProject.current !== project) return false;
      setImpact(value);
      // Окно и «Без производства» имеют смысл, только если перенос сохранит пригодные материалы:
      // устаревшие либо несовместимые с новым окном, FPS или источником выбором keep не исправить.
      const keepable = value.shots.some((shot) => shot.produced && !shot.nothingToKeep);
      if (!keepable && mode === 'production') return await writeScenes(draft, mode, [], value.productionVersion);
      else if (mode === 'keep' && !keepable) notify(KEEP_NOTHING_REASON, 'info');
      else {
        const request = { mode, ...draft, shots: value.shots, productionVersion: value.productionVersion };
        if (waitForConfirmation)
          return new Promise<boolean>((resolve) => {
            workflowSave.current = resolve;
            setSaveRequest(request);
          });
        setSaveRequest(request);
      }
      return false;
    } catch (error) {
      notify(describeError(error), 'error');
      return false;
    } finally {
      // Ожидание пользовательского выбора не держит busy: иначе кнопки открытого окна были бы заблокированы.
      setBusy(false);
    }
  };
  const saveScenes = async (mode: ScenesSaveMode): Promise<void> => {
    await requestScenesSave(mode);
  };
  const confirmSaveScenes = async (keep: string[] = []): Promise<void> => {
    if (!saveRequest) return;
    setBusy(true);
    try {
      const saved = await writeScenes(saveRequest, saveRequest.mode, keep, saveRequest.productionVersion);
      if (activeProject.current !== project) return;
      setSaveRequest(null);
      workflowSave.current?.(saved);
      workflowSave.current = null;
    } catch (error) {
      notify(describeError(error), 'error');
    } finally {
      setBusy(false);
    }
  };
  const cancelSaveScenes = (): void => {
    setSaveRequest(null);
    workflowSave.current?.(false);
    workflowSave.current = null;
  };
  // Последний известный расчёт; без него кнопка доступна, а нажатие пересчитывает затронутые планы.
  const keepUseless = foldersOnly || (!!impact && !impact.shots.some((shot) => shot.produced && !shot.nothingToKeep));

  const retry = (): void => {
    load().catch((error) => setLoadError(describeError(error)));
  };
  return {
    project,
    view,
    loadError,
    retry,
    scenes,
    setScenes,
    selected,
    setSelected: selectShot,
    revealShot,
    clearReveal,
    openShotState,
    openShot,
    problems,
    hasShots,
    brief,
    busy,
    cast,
    entityOptions,
    referenceOptions,
    propertiesOf,
    duration,
    scenesDirty,
    foldersOnly,
    folders,
    setFolders,
    pickPreviousFolder,
    editorResetKey,
    numberInputsValid,
    setNumberValidity,
    draftBackup,
    acceptWorkflowUpdate,
    resolveWorkflowDrafts,
    createScenario,
    partsFromTiming,
    updatePart,
    saveScenes,
    saveRequest,
    confirmSaveScenes,
    cancelSaveScenes,
    keepUseless,
    scenesInputProblem,
    notify
  };
}
