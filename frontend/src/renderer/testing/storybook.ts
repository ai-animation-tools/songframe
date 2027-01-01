/** Типизированное окружение историй: только локальные модели, без Wails, Go-сервисов и рабочего проекта. */
import type { Api } from '@shared/api';
import type { AppContextValue } from '../state';
import { unconfiguredStoryApi } from './storybook-api';

export type ApiOverrides = { [Group in keyof Api]?: Partial<Api[Group]> };

export interface StoryOptions {
  app?: Partial<AppContextValue>;
  route?: string;
  /** 'page' добавляет упрощённую шапку, обработку ?anchor= и показ маршрута для историй целых страниц. */
  shell?: 'block' | 'page';
  workspaceWidth?: number;
  createApi?: () => ApiOverrides | StoryApiSession;
}

export const STORY_VIDEO_PATH = '/mock/story-video.mp4';
export const STORY_IMAGE_PATH = '/mock/story-image.png';
export const STORY_TRACK_PATH = '/mock/story-track.mp3';

/** Допускаются только известные файлы витрины; неизвестный путь даёт видимую ошибку загрузки. */
export function storyFileUrl(path: string, baseUrl = globalThis.location?.href ?? 'http://storybook.local/iframe.html'): string {
  const normalized = path.replaceAll('\\', '/');
  const suffixIndex = normalized.search(/[?#]/);
  const file = suffixIndex < 0 ? normalized : normalized.slice(0, suffixIndex);
  const suffix = suffixIndex < 0 ? '' : normalized.slice(suffixIndex);
  const name = file.slice(file.lastIndexOf('/') + 1);
  const known = [
    'story-video.mp4',
    'story-image.png',
    'story-frame-a.png',
    'story-frame-b.png',
    'story-frame-square.png',
    'story-track.mp3',
    'story-derived-source-150.mp4',
    'story-derived-preview-92.mp4',
    'story-derived-preview-62.mp4',
    'story-derived-still-92.mp4'
  ];
  const relative = known.includes(name) ? `media/${name}` : 'media/missing-story-file';
  return new URL(relative + suffix, baseUrl).href;
}

function eventChannel<T>() {
  const listeners = new Set<(value: T) => void>();
  return {
    subscribe(listener: (value: T) => void): () => void {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
    emit(value: T): void {
      for (const listener of listeners) listener(value);
    },
    clear(): void {
      listeners.clear();
    }
  };
}

type EventPayload<Group extends keyof Api, Method extends keyof Api[Group]> = Api[Group][Method] extends (listener: (value: infer Value) => void) => () => void
  ? Value
  : never;

export interface StoryApiSession {
  api: Api;
  emit: {
    agentEvent(value: EventPayload<'agents', 'onEvent'>): void;
    notificationOpen(value: EventPayload<'notifications', 'onOpen'>): void;
    loginUrl(value: EventPayload<'environment', 'onLoginUrl'>): void;
    montageMessage(value: EventPayload<'montageWindow', 'onMessage'>): void;
    montageClosed(value: EventPayload<'montageWindow', 'onClosed'>): void;
    cameraMessage(value: EventPayload<'cameraWindow', 'onMessage'>): void;
    cameraClosed(value: EventPayload<'cameraWindow', 'onClosed'>): void;
    /** Нативный drop Wails: пути файлов для FileDropZone с данным id. */
    filesDropped(value: EventPayload<'shell', 'onFilesDropped'>): void;
  };
  /** Таймеры, object URL и регистрации провайдеров принадлежат создавшей их истории. */
  onCleanup(cleanup: () => void): void;
  dispose(): void;
}

/** Закрытие сессии отличаем от ошибки самой модели, даже если у них совпала диагностика. */
export class StorySessionClosedError extends Error {
  constructor() {
    super('Storybook: сессия истории уже закрыта.');
  }
}

/** Каждый вызов создаёт отдельные методы и подписки; полный Api проверяется компилятором. */
export function createStoryApi(overrides: ApiOverrides = {}): StoryApiSession {
  const agent = eventChannel<EventPayload<'agents', 'onEvent'>>();
  const notification = eventChannel<EventPayload<'notifications', 'onOpen'>>();
  const login = eventChannel<EventPayload<'environment', 'onLoginUrl'>>();
  const message = eventChannel<EventPayload<'montageWindow', 'onMessage'>>();
  const closed = eventChannel<EventPayload<'montageWindow', 'onClosed'>>();
  const cameraMessage = eventChannel<EventPayload<'cameraWindow', 'onMessage'>>();
  const cameraClosed = eventChannel<EventPayload<'cameraWindow', 'onClosed'>>();
  const dropped = eventChannel<EventPayload<'shell', 'onFilesDropped'>>();
  const cleanups = new Set<() => void>();
  let disposed = false;
  const defaults = unconfiguredStoryApi();
  const assertActive = (): void => {
    if (disposed) throw new StorySessionClosedError();
  };
  // Отложенный ответ прежней истории отклоняется до продолжения её цепочки действий.
  const guardedAsync =
    <Args extends unknown[], Result>(operation: (...args: Args) => Promise<Result>) =>
    async (...args: Args): Promise<Result> => {
      assertActive();
      const result = await operation(...args);
      assertActive();
      return result;
    };
  const guardedSync =
    <Args extends unknown[], Result>(operation: (...args: Args) => Result) =>
    (...args: Args): Result => {
      assertActive();
      return operation(...args);
    };
  const merged: Api = {
    ...defaults,
    ai: { ...defaults.ai, ...overrides.ai },
    updates: { ...defaults.updates, ...overrides.updates },
    referenceImages: { ...defaults.referenceImages, ...overrides.referenceImages },
    derivedShots: { ...defaults.derivedShots, ...overrides.derivedShots },
    effects: { ...defaults.effects, ...overrides.effects },
    montage: { ...defaults.montage, ...overrides.montage },
    montageWindow: { ...defaults.montageWindow, onMessage: message.subscribe, onClosed: closed.subscribe, ...overrides.montageWindow },
    cameraWindow: { ...defaults.cameraWindow, onMessage: cameraMessage.subscribe, onClosed: cameraClosed.subscribe, ...overrides.cameraWindow },
    notifications: { ...defaults.notifications, onOpen: notification.subscribe, ...overrides.notifications },
    media: { ...defaults.media, ...overrides.media },
    videoReview: { ...defaults.videoReview, ...overrides.videoReview },
    productionWorkflow: { ...defaults.productionWorkflow, ...overrides.productionWorkflow },
    scenarioWorkflow: { ...defaults.scenarioWorkflow, ...overrides.scenarioWorkflow },
    agents: { ...defaults.agents, onEvent: agent.subscribe, ...overrides.agents },
    app: { ...defaults.app, ...overrides.app },
    projects: { ...defaults.projects, ...overrides.projects },
    sheets: { ...defaults.sheets, ...overrides.sheets },
    sources: { ...defaults.sources, ...overrides.sources },
    savedLooks: { ...defaults.savedLooks, ...overrides.savedLooks },
    timing: { ...defaults.timing, ...overrides.timing },
    cast: { ...defaults.cast, ...overrides.cast },
    schemes: { ...defaults.schemes, ...overrides.schemes },
    scenario: { ...defaults.scenario, ...overrides.scenario },
    production: { ...defaults.production, ...overrides.production },
    spend: { ...defaults.spend, ...overrides.spend },
    animatic: { ...defaults.animatic, ...overrides.animatic },
    promptLog: { ...defaults.promptLog, ...overrides.promptLog },
    projectHistory: { ...defaults.projectHistory, ...overrides.projectHistory },
    checks: { ...defaults.checks, ...overrides.checks },
    jobs: { ...defaults.jobs, ...overrides.jobs },
    diagnostics: { ...defaults.diagnostics, ...overrides.diagnostics },
    environment: { ...defaults.environment, onLoginUrl: login.subscribe, ...overrides.environment },
    tools: { ...defaults.tools, ...overrides.tools },
    dialog: { ...defaults.dialog, ...overrides.dialog },
    shell: { ...defaults.shell, fileUrl: storyFileUrl, onBeforeClose: () => () => undefined, onFilesDropped: dropped.subscribe, ...overrides.shell },
    components: { ...defaults.components, ...overrides.components }
  };
  const api: Api = {
    ai: {
      access: guardedAsync(merged.ai.access)
    },
    updates: {
      view: guardedAsync(merged.updates.view),
      check: guardedAsync(merged.updates.check),
      download: guardedAsync(merged.updates.download),
      install: guardedAsync(merged.updates.install)
    },
    referenceImages: {
      list: guardedAsync(merged.referenceImages.list),
      resume: guardedAsync(merged.referenceImages.resume),
      inspect: guardedAsync(merged.referenceImages.inspect),
      context: guardedAsync(merged.referenceImages.context),
      create: guardedAsync(merged.referenceImages.create),
      prepare: guardedAsync(merged.referenceImages.prepare),
      generate: guardedAsync(merged.referenceImages.generate),
      view: guardedAsync(merged.referenceImages.view),
      accept: guardedAsync(merged.referenceImages.accept),
      close: guardedAsync(merged.referenceImages.close),
      attach: guardedAsync(merged.referenceImages.attach)
    },
    effects: {
      view: guardedAsync(merged.effects.view),
      preview: guardedAsync(merged.effects.preview),
      render: guardedAsync(merged.effects.render),
      remove: guardedAsync(merged.effects.remove)
    },
    derivedShots: {
      view: guardedAsync(merged.derivedShots.view),
      save: guardedAsync(merged.derivedShots.save),
      build: guardedAsync(merged.derivedShots.build),
      accept: guardedAsync(merged.derivedShots.accept)
    },
    montage: {
      view: guardedAsync(merged.montage.view),
      load: guardedAsync(merged.montage.load),
      save: guardedAsync(merged.montage.save),
      remove: guardedAsync(merged.montage.remove),
      export: guardedAsync(merged.montage.export),
      apply: guardedAsync(merged.montage.apply),
      saveVideo: guardedAsync(merged.montage.saveVideo)
    },
    montageWindow: {
      open: guardedAsync(merged.montageWindow.open),
      close: guardedAsync(merged.montageWindow.close),
      send: guardedSync(merged.montageWindow.send),
      onMessage: guardedSync(merged.montageWindow.onMessage),
      onClosed: guardedSync(merged.montageWindow.onClosed)
    },
    cameraWindow: {
      open: guardedAsync(merged.cameraWindow.open),
      close: guardedAsync(merged.cameraWindow.close),
      send: guardedSync(merged.cameraWindow.send),
      onMessage: guardedSync(merged.cameraWindow.onMessage),
      onClosed: guardedSync(merged.cameraWindow.onClosed)
    },
    notifications: {
      onOpen: guardedSync(merged.notifications.onOpen)
    },
    media: {
      capabilities: guardedAsync(merged.media.capabilities)
    },
    videoReview: {
      view: guardedAsync(merged.videoReview.view),
      start: guardedAsync(merged.videoReview.start),
      cancel: guardedAsync(merged.videoReview.cancel)
    },
    productionWorkflow: {
      view: guardedAsync(merged.productionWorkflow.view),
      start: guardedAsync(merged.productionWorkflow.start),
      apply: guardedAsync(merged.productionWorkflow.apply),
      applyAnswered: guardedAsync(merged.productionWorkflow.applyAnswered),
      discard: guardedAsync(merged.productionWorkflow.discard),
      fixScenario: guardedAsync(merged.productionWorkflow.fixScenario),
      prepareFinal: guardedAsync(merged.productionWorkflow.prepareFinal),
      retryWithFrames: guardedAsync(merged.productionWorkflow.retryWithFrames),
      retryFirstFrame: guardedAsync(merged.productionWorkflow.retryFirstFrame),
      generateFrames: guardedAsync(merged.productionWorkflow.generateFrames),
      importFrames: guardedAsync(merged.productionWorkflow.importFrames),
      buildManual: guardedAsync(merged.productionWorkflow.buildManual),
      prepareRequest: guardedAsync(merged.productionWorkflow.prepareRequest),
      requestOptions: guardedAsync(merged.productionWorkflow.requestOptions),
      setGenerationMethod: guardedAsync(merged.productionWorkflow.setGenerationMethod),
      editOptions: guardedAsync(merged.productionWorkflow.editOptions),
      externalEditOptions: guardedAsync(merged.productionWorkflow.externalEditOptions),
      shootingChoices: guardedAsync(merged.productionWorkflow.shootingChoices),
      startShootingAdvice: guardedAsync(merged.productionWorkflow.startShootingAdvice),
      shootingAdvice: guardedAsync(merged.productionWorkflow.shootingAdvice),
      createEdit: guardedAsync(merged.productionWorkflow.createEdit),
      approveReferences: guardedAsync(merged.productionWorkflow.approveReferences),
      removeReference: guardedAsync(merged.productionWorkflow.removeReference),
      replaceReference: guardedAsync(merged.productionWorkflow.replaceReference),
      saveComposition: guardedAsync(merged.productionWorkflow.saveComposition),
      setComposition: guardedAsync(merged.productionWorkflow.setComposition),
      saveOwn: guardedAsync(merged.productionWorkflow.saveOwn),
      referenceImages: guardedAsync(merged.productionWorkflow.referenceImages)
    },
    scenarioWorkflow: {
      view: guardedAsync(merged.scenarioWorkflow.view),
      start: guardedAsync(merged.scenarioWorkflow.start),
      apply: guardedAsync(merged.scenarioWorkflow.apply),
      approveCurrent: guardedAsync(merged.scenarioWorkflow.approveCurrent),
      saveRevisionDraft: guardedAsync(merged.scenarioWorkflow.saveRevisionDraft),
      approveStory: guardedAsync(merged.scenarioWorkflow.approveStory),
      approveCast: guardedAsync(merged.scenarioWorkflow.approveCast),
      approveScenes: guardedAsync(merged.scenarioWorkflow.approveScenes),
      discard: guardedAsync(merged.scenarioWorkflow.discard),
      checkView: guardedAsync(merged.scenarioWorkflow.checkView),
      startCheck: guardedAsync(merged.scenarioWorkflow.startCheck),
      checkFixPreview: guardedAsync(merged.scenarioWorkflow.checkFixPreview),
      applyCheckFixes: guardedAsync(merged.scenarioWorkflow.applyCheckFixes),
      resolveCheckIssue: guardedAsync(merged.scenarioWorkflow.resolveCheckIssue),
      adviceView: guardedAsync(merged.scenarioWorkflow.adviceView),
      startAdvice: guardedAsync(merged.scenarioWorkflow.startAdvice),
      saveAdvice: guardedAsync(merged.scenarioWorkflow.saveAdvice),
      entityShots: guardedAsync(merged.scenarioWorkflow.entityShots)
    },
    agents: {
      getSettings: guardedAsync(merged.agents.getSettings),
      getProviderSettings: guardedAsync(merged.agents.getProviderSettings),
      saveProviderSettings: guardedAsync(merged.agents.saveProviderSettings),
      saveSettings: guardedAsync(merged.agents.saveSettings),
      check: guardedAsync(merged.agents.check),
      account: guardedAsync(merged.agents.account),
      models: guardedAsync(merged.agents.models),
      start: guardedAsync(merged.agents.start),
      cancel: guardedAsync(merged.agents.cancel),
      get: guardedAsync(merged.agents.get),
      list: guardedAsync(merged.agents.list),
      onEvent: guardedSync(merged.agents.onEvent)
    },
    app: {
      state: guardedAsync(merged.app.state)
    },
    projects: {
      open: guardedAsync(merged.projects.open),
      create: guardedAsync(merged.projects.create),
      validateNew: guardedAsync(merged.projects.validateNew),
      status: guardedAsync(merged.projects.status),
      rename: guardedAsync(merged.projects.rename),
      close: guardedAsync(merged.projects.close),
      forget: guardedAsync(merged.projects.forget),
      settings: guardedAsync(merged.projects.settings),
      saveSettings: guardedAsync(merged.projects.saveSettings),
      readDraft: guardedAsync(merged.projects.readDraft),
      writeDraft: guardedAsync(merged.projects.writeDraft),
      removeDraft: guardedAsync(merged.projects.removeDraft)
    },
    sheets: {
      open: guardedAsync(merged.sheets.open),
      import: guardedAsync(merged.sheets.import),
      save: guardedAsync(merged.sheets.save),
      export: guardedAsync(merged.sheets.export)
    },
    sources: {
      view: guardedAsync(merged.sources.view),
      validate: guardedAsync(merged.sources.validate),
      save: guardedAsync(merged.sources.save)
    },
    savedLooks: {
      view: guardedAsync(merged.savedLooks.view),
      create: guardedAsync(merged.savedLooks.create),
      bind: guardedAsync(merged.savedLooks.bind),
      unbind: guardedAsync(merged.savedLooks.unbind),
      remove: guardedAsync(merged.savedLooks.remove),
      shot: guardedAsync(merged.savedLooks.shot)
    },
    timing: {
      vocalsView: guardedAsync(merged.timing.vocalsView),
      downloadVocalModel: guardedAsync(merged.timing.downloadVocalModel),
      separateVocals: guardedAsync(merged.timing.separateVocals),
      selectVocal: guardedAsync(merged.timing.selectVocal),
      deleteVocal: guardedAsync(merged.timing.deleteVocal),
      songModelSetup: guardedAsync(merged.timing.songModelSetup),
      downloadSongModels: guardedAsync(merged.timing.downloadSongModels),
      start: guardedAsync(merged.timing.start),
      cancel: guardedAsync(merged.timing.cancel),
      view: guardedAsync(merged.timing.view),
      save: guardedAsync(merged.timing.save)
    },
    cast: {
      view: guardedAsync(merged.cast.view),
      init: guardedAsync(merged.cast.init),
      save: guardedAsync(merged.cast.save),
      saveKeeping: guardedAsync(merged.cast.saveKeeping),
      saveImpact: guardedAsync(merged.cast.saveImpact)
    },
    schemes: {
      view: guardedAsync(merged.schemes.view),
      save: guardedAsync(merged.schemes.save),
      frame: guardedAsync(merged.schemes.frame)
    },
    scenario: {
      status: guardedAsync(merged.scenario.status),
      view: guardedAsync(merged.scenario.view),
      saveScenes: guardedAsync(merged.scenario.saveScenes),
      saveWithPrevious: guardedAsync(merged.scenario.saveWithPrevious),
      saveScenesKeeping: guardedAsync(merged.scenario.saveScenesKeeping),
      saveImpact: guardedAsync(merged.scenario.saveImpact),
      validateScenes: guardedAsync(merged.scenario.validateScenes),
      brief: guardedAsync(merged.scenario.brief)
    },
    production: {
      view: guardedAsync(merged.production.view),
      decide: guardedAsync(merged.production.decide),
      reopenFrame: guardedAsync(merged.production.reopenFrame),
      restoreFrame: guardedAsync(merged.production.restoreFrame),
      replaceFrame: guardedAsync(merged.production.replaceFrame),
      keepPackageForScene: guardedAsync(merged.production.keepPackageForScene),
      keepAcceptedForScene: guardedAsync(merged.production.keepAcceptedForScene),
      addKeyframeNote: guardedAsync(merged.production.addKeyframeNote),
      setKeyframeNote: guardedAsync(merged.production.setKeyframeNote),
      quote: guardedAsync(merged.production.quote),
      submit: guardedAsync(merged.production.submit),
      resume: guardedAsync(merged.production.resume),
      attachResult: guardedAsync(merged.production.attachResult),
      attachManual: guardedAsync(merged.production.attachManual),
      replaceManual: guardedAsync(merged.production.replaceManual),
      attachOwnVideo: guardedAsync(merged.production.attachOwnVideo),
      markNotCreated: guardedAsync(merged.production.markNotCreated),
      selectImage: guardedAsync(merged.production.selectImage),
      regenerate: guardedAsync(merged.production.regenerate),
      accept: guardedAsync(merged.production.accept),
      staticShot: guardedAsync(merged.production.staticShot),
      saveStaticRecipe: guardedAsync(merged.production.saveStaticRecipe),
      buildStatic: guardedAsync(merged.production.buildStatic),
      acceptStatic: guardedAsync(merged.production.acceptStatic),
      contactSheet: guardedAsync(merged.production.contactSheet),
      speechPlan: guardedAsync(merged.production.speechPlan),
      acceptedKit: guardedAsync(merged.production.acceptedKit),
      spend: guardedAsync(merged.production.spend),
      projectSpend: guardedAsync(merged.production.projectSpend),
      setSpendAmount: guardedAsync(merged.production.setSpendAmount),
      priceAccepted: guardedAsync(merged.production.priceAccepted),
      acceptCleanup: guardedAsync(merged.production.acceptCleanup),
      resultMedia: guardedAsync(merged.production.resultMedia),
      kitMedia: guardedAsync(merged.production.kitMedia),
      cutPreview: guardedAsync(merged.production.cutPreview),
      recut: guardedAsync(merged.production.recut),
      recutPreview: guardedAsync(merged.production.recutPreview),
      takeFrame: guardedAsync(merged.production.takeFrame),
      prepareSpeech: guardedAsync(merged.production.prepareSpeech),
      reopenQuestion: guardedAsync(merged.production.reopenQuestion),
      discardAttempt: guardedAsync(merged.production.discardAttempt),
      exportBundle: guardedAsync(merged.production.exportBundle),
      listBundles: guardedAsync(merged.production.listBundles),
      removeBundle: guardedAsync(merged.production.removeBundle)
    },
    spend: {
      page: guardedAsync(merged.spend.page),
      setDate: guardedAsync(merged.spend.setDate),
      addOutside: guardedAsync(merged.spend.addOutside),
      updateOutside: guardedAsync(merged.spend.updateOutside),
      deleteOutside: guardedAsync(merged.spend.deleteOutside),
      exportCsv: guardedAsync(merged.spend.exportCsv),
      purchases: guardedAsync(merged.spend.purchases),
      savePurchases: guardedAsync(merged.spend.savePurchases)
    },
    projectHistory: {
      status: guardedAsync(merged.projectHistory.status),
      save: guardedAsync(merged.projectHistory.save),
      checkpoint: guardedAsync(merged.projectHistory.checkpoint),
      points: guardedAsync(merged.projectHistory.points),
      restore: guardedAsync(merged.projectHistory.restore),
      compareScenario: guardedAsync(merged.projectHistory.compareScenario)
    },
    promptLog: {
      list: guardedAsync(merged.promptLog.list),
      get: guardedAsync(merged.promptLog.get)
    },
    animatic: {
      view: guardedAsync(merged.animatic.view),
      build: guardedAsync(merged.animatic.build),
      fragment: guardedAsync(merged.animatic.fragment)
    },
    checks: {
      list: guardedAsync(merged.checks.list),
      run: guardedAsync(merged.checks.run),
      runAll: guardedAsync(merged.checks.runAll),
      updateViews: guardedAsync(merged.checks.updateViews),
      buildReview: guardedAsync(merged.checks.buildReview),
      listReviews: guardedAsync(merged.checks.listReviews),
      removeReview: guardedAsync(merged.checks.removeReview)
    },
    jobs: {
      list: guardedAsync(merged.jobs.list),
      get: guardedAsync(merged.jobs.get),
      saveHistory: guardedAsync(merged.jobs.saveHistory),
      copyText: guardedAsync(merged.jobs.copyText)
    },
    diagnostics: {
      reportRendererError: guardedSync(merged.diagnostics.reportRendererError),
      crashNotice: guardedAsync(merged.diagnostics.crashNotice),
      previousSession: guardedAsync(merged.diagnostics.previousSession),
      saveReport: guardedAsync(merged.diagnostics.saveReport)
    },
    environment: {
      check: guardedAsync(merged.environment.check),
      loginProvider: guardedAsync(merged.environment.loginProvider),
      cancelLogin: guardedAsync(merged.environment.cancelLogin),
      activeLogins: guardedAsync(merged.environment.activeLogins),
      onLoginUrl: guardedSync(merged.environment.onLoginUrl),
      providerAuth: guardedAsync(merged.environment.providerAuth),
      providerBalance: guardedAsync(merged.environment.providerBalance)
    },
    tools: {
      run: guardedAsync(merged.tools.run)
    },
    dialog: {
      pickFolder: guardedAsync(merged.dialog.pickFolder),
      pickFiles: guardedAsync(merged.dialog.pickFiles)
    },
    shell: {
      openPath: guardedAsync(merged.shell.openPath),
      openExternal: guardedAsync(merged.shell.openExternal),
      readText: guardedAsync(merged.shell.readText),
      clipboardText: guardedAsync(merged.shell.clipboardText),
      setFullscreen: guardedAsync(merged.shell.setFullscreen),
      fileUrl: guardedSync(merged.shell.fileUrl),
      onBeforeClose: guardedSync(merged.shell.onBeforeClose),
      onFilesDropped: guardedSync(merged.shell.onFilesDropped)
    },
    components: {
      state: guardedAsync(merged.components.state),
      connect: guardedAsync(merged.components.connect),
      download: guardedAsync(merged.components.download),
      configure: guardedAsync(merged.components.configure),
      check: guardedAsync(merged.components.check),
      cancel: guardedAsync(merged.components.cancel),
      catalog: guardedAsync(merged.components.catalog),
      installation: guardedAsync(merged.components.installation),
      install: guardedAsync(merged.components.install),
      cancelInstall: guardedAsync(merged.components.cancelInstall),
      chooseDirectory: guardedAsync(merged.components.chooseDirectory),
      chooseFile: guardedAsync(merged.components.chooseFile)
    }
  };
  return {
    api,
    emit: {
      agentEvent: agent.emit,
      notificationOpen: notification.emit,
      loginUrl: login.emit,
      montageMessage: message.emit,
      montageClosed: closed.emit,
      cameraMessage: cameraMessage.emit,
      cameraClosed: cameraClosed.emit,
      filesDropped: dropped.emit
    },
    onCleanup(cleanup) {
      if (disposed) cleanup();
      else cleanups.add(cleanup);
    },
    dispose() {
      if (disposed) return;
      disposed = true;
      agent.clear();
      notification.clear();
      login.clear();
      message.clear();
      closed.clear();
      cameraMessage.clear();
      cameraClosed.clear();
      dropped.clear();
      for (const cleanup of cleanups) cleanup();
      cleanups.clear();
    }
  };
}
