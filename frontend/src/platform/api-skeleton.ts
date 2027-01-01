/**
 * Типополный каркас window.api: createApi заменяет каждый метод вызовом binding Wails.
 * Каркас нужен, чтобы новый метод контракта сразу требовал записи здесь и в адаптере;
 * незаменённый метод бросает ошибку программиста, а тест адаптера проверяет, что таких не осталось.
 */
import type { Api } from '@shared/api';

export type ApiMethod = { [Group in keyof Api]: `${Group}.${Extract<keyof Api[Group], string>}` }[keyof Api];

/** Заглушки каркаса: по ним тест отличает незаменённый метод от реализации адаптера. */
const stubs = new WeakSet<object>();

/** Пропуск реализации в createApi. Имя метода доступно разработчику независимо от языка диагностики. */
export class ApiStubError extends Error {
  constructor(public readonly method: ApiMethod) {
    // eslint-disable-next-line no-restricted-syntax -- внутренняя диагностика каркаса, пользователю не показывается.
    super(`Метод window.api ${method} не подключён к binding Wails.`);
  }
}

/** Заглушка метода: вызов означает пропуск в createApi, а не отказ работающего Go-сервиса. */
function stub(method: ApiMethod): () => never {
  const fn = (): never => {
    throw new ApiStubError(method);
  };
  stubs.add(fn);
  return fn;
}

/** true — метод остался заглушкой каркаса и не подключён адаптером. */
export function isApiStub(value: unknown): value is () => never {
  return typeof value === 'function' && stubs.has(value);
}

/** Создаёт каркас со всеми методами контракта; каждый вызов даёт новый объект для заполнения. */
export function apiSkeleton(): Api {
  return {
    ai: {
      access: stub('ai.access')
    },
    referenceImages: {
      list: stub('referenceImages.list'),
      resume: stub('referenceImages.resume'),
      inspect: stub('referenceImages.inspect'),
      prepare: stub('referenceImages.prepare'),
      generate: stub('referenceImages.generate'),
      view: stub('referenceImages.view'),
      close: stub('referenceImages.close'),
      context: stub('referenceImages.context'),
      create: stub('referenceImages.create'),
      accept: stub('referenceImages.accept'),
      attach: stub('referenceImages.attach')
    },
    effects: {
      view: stub('effects.view'),
      preview: stub('effects.preview'),
      render: stub('effects.render'),
      remove: stub('effects.remove')
    },
    derivedShots: {
      view: stub('derivedShots.view'),
      save: stub('derivedShots.save'),
      build: stub('derivedShots.build'),
      accept: stub('derivedShots.accept')
    },
    montage: {
      view: stub('montage.view'),
      load: stub('montage.load'),
      save: stub('montage.save'),
      remove: stub('montage.remove'),
      export: stub('montage.export'),
      apply: stub('montage.apply'),
      saveVideo: stub('montage.saveVideo')
    },
    montageWindow: {
      open: stub('montageWindow.open'),
      close: stub('montageWindow.close'),
      send: stub('montageWindow.send'),
      onMessage: stub('montageWindow.onMessage'),
      onClosed: stub('montageWindow.onClosed')
    },
    cameraWindow: {
      open: stub('cameraWindow.open'),
      close: stub('cameraWindow.close'),
      send: stub('cameraWindow.send'),
      onMessage: stub('cameraWindow.onMessage'),
      onClosed: stub('cameraWindow.onClosed')
    },
    updates: {
      view: stub('updates.view'),
      check: stub('updates.check'),
      download: stub('updates.download'),
      install: stub('updates.install')
    },
    videoReview: {
      view: stub('videoReview.view'),
      start: stub('videoReview.start'),
      cancel: stub('videoReview.cancel')
    },
    notifications: {
      onOpen: stub('notifications.onOpen')
    },
    media: {
      capabilities: stub('media.capabilities')
    },
    productionWorkflow: {
      view: stub('productionWorkflow.view'),
      start: stub('productionWorkflow.start'),
      apply: stub('productionWorkflow.apply'),
      applyAnswered: stub('productionWorkflow.applyAnswered'),
      discard: stub('productionWorkflow.discard'),
      fixScenario: stub('productionWorkflow.fixScenario'),
      prepareFinal: stub('productionWorkflow.prepareFinal'),
      retryWithFrames: stub('productionWorkflow.retryWithFrames'),
      retryFirstFrame: stub('productionWorkflow.retryFirstFrame'),
      generateFrames: stub('productionWorkflow.generateFrames'),
      importFrames: stub('productionWorkflow.importFrames'),
      buildManual: stub('productionWorkflow.buildManual'),
      prepareRequest: stub('productionWorkflow.prepareRequest'),
      requestOptions: stub('productionWorkflow.requestOptions'),
      setGenerationMethod: stub('productionWorkflow.setGenerationMethod'),
      editOptions: stub('productionWorkflow.editOptions'),
      externalEditOptions: stub('productionWorkflow.externalEditOptions'),
      shootingChoices: stub('productionWorkflow.shootingChoices'),
      startShootingAdvice: stub('productionWorkflow.startShootingAdvice'),
      shootingAdvice: stub('productionWorkflow.shootingAdvice'),
      createEdit: stub('productionWorkflow.createEdit'),
      approveReferences: stub('productionWorkflow.approveReferences'),
      removeReference: stub('productionWorkflow.removeReference'),
      replaceReference: stub('productionWorkflow.replaceReference'),
      saveComposition: stub('productionWorkflow.saveComposition'),
      setComposition: stub('productionWorkflow.setComposition'),
      saveOwn: stub('productionWorkflow.saveOwn'),
      referenceImages: stub('productionWorkflow.referenceImages')
    },
    scenarioWorkflow: {
      view: stub('scenarioWorkflow.view'),
      start: stub('scenarioWorkflow.start'),
      apply: stub('scenarioWorkflow.apply'),
      saveRevisionDraft: stub('scenarioWorkflow.saveRevisionDraft'),
      approveStory: stub('scenarioWorkflow.approveStory'),
      approveCast: stub('scenarioWorkflow.approveCast'),
      approveCurrent: stub('scenarioWorkflow.approveCurrent'),
      approveScenes: stub('scenarioWorkflow.approveScenes'),
      discard: stub('scenarioWorkflow.discard'),
      checkView: stub('scenarioWorkflow.checkView'),
      startCheck: stub('scenarioWorkflow.startCheck'),
      checkFixPreview: stub('scenarioWorkflow.checkFixPreview'),
      applyCheckFixes: stub('scenarioWorkflow.applyCheckFixes'),
      resolveCheckIssue: stub('scenarioWorkflow.resolveCheckIssue'),
      adviceView: stub('scenarioWorkflow.adviceView'),
      startAdvice: stub('scenarioWorkflow.startAdvice'),
      saveAdvice: stub('scenarioWorkflow.saveAdvice'),
      entityShots: stub('scenarioWorkflow.entityShots')
    },
    agents: {
      getSettings: stub('agents.getSettings'),
      getProviderSettings: stub('agents.getProviderSettings'),
      saveProviderSettings: stub('agents.saveProviderSettings'),
      saveSettings: stub('agents.saveSettings'),
      check: stub('agents.check'),
      account: stub('agents.account'),
      models: stub('agents.models'),
      start: stub('agents.start'),
      cancel: stub('agents.cancel'),
      get: stub('agents.get'),
      list: stub('agents.list'),
      onEvent: stub('agents.onEvent')
    },
    app: {
      state: stub('app.state')
    },
    projects: {
      open: stub('projects.open'),
      create: stub('projects.create'),
      validateNew: stub('projects.validateNew'),
      status: stub('projects.status'),
      rename: stub('projects.rename'),
      close: stub('projects.close'),
      forget: stub('projects.forget'),
      settings: stub('projects.settings'),
      saveSettings: stub('projects.saveSettings'),
      readDraft: stub('projects.readDraft'),
      writeDraft: stub('projects.writeDraft'),
      removeDraft: stub('projects.removeDraft')
    },
    sheets: { open: stub('sheets.open'), import: stub('sheets.import'), save: stub('sheets.save'), export: stub('sheets.export') },
    sources: {
      view: stub('sources.view'),
      validate: stub('sources.validate'),
      save: stub('sources.save')
    },
    savedLooks: {
      view: stub('savedLooks.view'),
      create: stub('savedLooks.create'),
      bind: stub('savedLooks.bind'),
      unbind: stub('savedLooks.unbind'),
      remove: stub('savedLooks.remove'),
      shot: stub('savedLooks.shot')
    },
    timing: {
      vocalsView: stub('timing.vocalsView'),
      downloadVocalModel: stub('timing.downloadVocalModel'),
      separateVocals: stub('timing.separateVocals'),
      selectVocal: stub('timing.selectVocal'),
      deleteVocal: stub('timing.deleteVocal'),
      songModelSetup: stub('timing.songModelSetup'),
      downloadSongModels: stub('timing.downloadSongModels'),
      start: stub('timing.start'),
      cancel: stub('timing.cancel'),
      view: stub('timing.view'),
      save: stub('timing.save')
    },
    cast: {
      view: stub('cast.view'),
      init: stub('cast.init'),
      save: stub('cast.save'),
      saveKeeping: stub('cast.saveKeeping'),
      saveImpact: stub('cast.saveImpact')
    },
    schemes: {
      view: stub('schemes.view'),
      save: stub('schemes.save'),
      frame: stub('schemes.frame')
    },
    scenario: {
      status: stub('scenario.status'),
      view: stub('scenario.view'),
      saveScenes: stub('scenario.saveScenes'),
      saveWithPrevious: stub('scenario.saveWithPrevious'),
      saveScenesKeeping: stub('scenario.saveScenesKeeping'),
      saveImpact: stub('scenario.saveImpact'),
      validateScenes: stub('scenario.validateScenes'),
      brief: stub('scenario.brief')
    },
    production: {
      view: stub('production.view'),
      decide: stub('production.decide'),
      reopenFrame: stub('production.reopenFrame'),
      restoreFrame: stub('production.restoreFrame'),
      replaceFrame: stub('production.replaceFrame'),
      keepPackageForScene: stub('production.keepPackageForScene'),
      keepAcceptedForScene: stub('production.keepAcceptedForScene'),
      addKeyframeNote: stub('production.addKeyframeNote'),
      setKeyframeNote: stub('production.setKeyframeNote'),
      quote: stub('production.quote'),
      submit: stub('production.submit'),
      resume: stub('production.resume'),
      attachResult: stub('production.attachResult'),
      attachManual: stub('production.attachManual'),
      replaceManual: stub('production.replaceManual'),
      attachOwnVideo: stub('production.attachOwnVideo'),
      markNotCreated: stub('production.markNotCreated'),
      selectImage: stub('production.selectImage'),
      regenerate: stub('production.regenerate'),
      accept: stub('production.accept'),
      staticShot: stub('production.staticShot'),
      saveStaticRecipe: stub('production.saveStaticRecipe'),
      buildStatic: stub('production.buildStatic'),
      acceptStatic: stub('production.acceptStatic'),
      contactSheet: stub('production.contactSheet'),
      speechPlan: stub('production.speechPlan'),
      acceptedKit: stub('production.acceptedKit'),
      spend: stub('production.spend'),
      projectSpend: stub('production.projectSpend'),
      setSpendAmount: stub('production.setSpendAmount'),
      priceAccepted: stub('production.priceAccepted'),
      acceptCleanup: stub('production.acceptCleanup'),
      resultMedia: stub('production.resultMedia'),
      kitMedia: stub('production.kitMedia'),
      cutPreview: stub('production.cutPreview'),
      recut: stub('production.recut'),
      recutPreview: stub('production.recutPreview'),
      takeFrame: stub('production.takeFrame'),
      prepareSpeech: stub('production.prepareSpeech'),
      reopenQuestion: stub('production.reopenQuestion'),
      discardAttempt: stub('production.discardAttempt'),
      exportBundle: stub('production.exportBundle'),
      listBundles: stub('production.listBundles'),
      removeBundle: stub('production.removeBundle')
    },
    spend: {
      page: stub('spend.page'),
      setDate: stub('spend.setDate'),
      addOutside: stub('spend.addOutside'),
      updateOutside: stub('spend.updateOutside'),
      deleteOutside: stub('spend.deleteOutside'),
      exportCsv: stub('spend.exportCsv'),
      purchases: stub('spend.purchases'),
      savePurchases: stub('spend.savePurchases')
    },
    projectHistory: {
      status: stub('projectHistory.status'),
      save: stub('projectHistory.save'),
      checkpoint: stub('projectHistory.checkpoint'),
      points: stub('projectHistory.points'),
      restore: stub('projectHistory.restore'),
      compareScenario: stub('projectHistory.compareScenario')
    },
    promptLog: {
      list: stub('promptLog.list'),
      get: stub('promptLog.get')
    },
    animatic: {
      view: stub('animatic.view'),
      build: stub('animatic.build'),
      fragment: stub('animatic.fragment')
    },
    checks: {
      list: stub('checks.list'),
      run: stub('checks.run'),
      runAll: stub('checks.runAll'),
      updateViews: stub('checks.updateViews'),
      buildReview: stub('checks.buildReview'),
      listReviews: stub('checks.listReviews'),
      removeReview: stub('checks.removeReview')
    },
    jobs: {
      list: stub('jobs.list'),
      get: stub('jobs.get'),
      saveHistory: stub('jobs.saveHistory'),
      copyText: stub('jobs.copyText')
    },
    diagnostics: {
      reportRendererError: stub('diagnostics.reportRendererError'),
      crashNotice: stub('diagnostics.crashNotice'),
      previousSession: stub('diagnostics.previousSession'),
      saveReport: stub('diagnostics.saveReport')
    },
    environment: {
      check: stub('environment.check'),
      loginProvider: stub('environment.loginProvider'),
      activeLogins: stub('environment.activeLogins'),
      cancelLogin: stub('environment.cancelLogin'),
      onLoginUrl: stub('environment.onLoginUrl'),
      providerAuth: stub('environment.providerAuth'),
      providerBalance: stub('environment.providerBalance')
    },
    tools: {
      run: stub('tools.run')
    },
    dialog: {
      pickFolder: stub('dialog.pickFolder'),
      pickFiles: stub('dialog.pickFiles')
    },
    shell: {
      openPath: stub('shell.openPath'),
      openExternal: stub('shell.openExternal'),
      readText: stub('shell.readText'),
      clipboardText: stub('shell.clipboardText'),
      setFullscreen: stub('shell.setFullscreen'),
      fileUrl: stub('shell.fileUrl'),
      onBeforeClose: stub('shell.onBeforeClose'),
      onFilesDropped: stub('shell.onFilesDropped')
    },
    components: {
      state: stub('components.state'),
      connect: stub('components.connect'),
      download: stub('components.download'),
      configure: stub('components.configure'),
      check: stub('components.check'),
      cancel: stub('components.cancel'),
      catalog: stub('components.catalog'),
      installation: stub('components.installation'),
      install: stub('components.install'),
      cancelInstall: stub('components.cancelInstall'),
      chooseDirectory: stub('components.chooseDirectory'),
      chooseFile: stub('components.chooseFile')
    }
  };
}
