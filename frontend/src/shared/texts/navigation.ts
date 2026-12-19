/** Названия страниц и целей текстовых ссылок; маршруты и якоря остаются в навигации renderer. */
export const navigationTexts = {
  menu: 'Главное меню',
  groups: { project: 'Проект', preparation: 'Подготовка', production: 'Производство', accounting: 'Учёт', app: 'Приложение' },
  pages: {
    projects: 'Проекты',
    project: 'Проект',
    newProject: 'Новый проект',
    sources: 'Исходники',
    timing: 'Тайминги',
    cast: 'Кастинг',
    schemes: 'Схемы',
    scenario: 'Сценарий',
    production: 'Производство',
    spend: 'Расход',
    montage: 'Монтаж пробы',
    effects: 'Эффекты',
    checks: 'Проверки',
    animatic: 'Аниматик',
    jobs: 'Журнал заданий',
    tools: 'Инструменты',
    settings: 'Настройки',
    components: 'Компоненты',
    help: 'Справка'
  },
  blocks: {
    productionFrames: 'Опоры',
    productionSpeech: 'Речь',
    productionLipSync: 'Речь (липсинк)',
    productionQueue: 'Очередь',
    checksProject: 'Проверки проекта',
    checksReview: 'Проба стыков',
    projectVideoGeneration: 'Генерация видео',
    projectImageGeneration: 'Генерация изображений',
    projectAnimaticName: 'Имя MP4 аниматика'
  },
  // Падежные формы нужны распознаванию ссылок в уже существующих русских сообщениях.
  pageForms: {
    sourcesPrepositional: 'Исходниках',
    timingPrepositional: 'Таймингах',
    timingGenitive: 'Таймингов',
    castPrepositional: 'Кастинге',
    schemesPrepositional: 'Схемах',
    scenarioPrepositional: 'Сценарии',
    productionPrepositional: 'Производстве',
    checksPrepositional: 'Проверках',
    animaticPrepositional: 'Аниматике',
    jobsPrepositional: 'Журнале заданий',
    toolsPrepositional: 'Инструментах',
    settingsPrepositional: 'Настройках',
    helpPrepositional: 'Справке'
  }
} as const;
