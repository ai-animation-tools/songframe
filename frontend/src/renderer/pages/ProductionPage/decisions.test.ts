/** Подтверждение платного действия проверяется на fake API, без запуска CLI и списания кредитов. */
import { describe, expect, it, vi } from 'vitest';
import type { Api } from '@shared/api';
import { productionTexts } from '@shared/texts/production';
import type { AcceptOptions, JobInfo, PackageView, ProductionView, ShotProduction } from '@shared/types';
import {
  acceptShownResult,
  type AcceptTarget,
  attemptOriginals,
  cleanupLines,
  decisionNoteKey,
  isQueuedPackage,
  regeneratedPackage,
  relocatedPackage,
  reviewMontageRoute,
  reviewShots,
  recutOptionsFor,
  recutTargetFor,
  sendConfirmedRequest,
  defaultAcceptOptions,
  unacceptedResults,
  withKitMedia,
  withResultMedia
} from './decisions';

function fixture(overrides: Partial<PackageView> = {}): PackageView {
  return {
    dir: '/fixture/package',
    relative: 'plan/batches/S01-attempt-01',
    shot: 'S01',
    decisionToken: 'shown-question-token',
    pendingDecision: { stage: 'request_choice', question: 'Отправить?', options: ['send'] },
    request: { sha256: 'shown-sha', attemptStatus: 'prepared' },
    ...overrides
  } as PackageView;
}

/** Считаем и прямую отправку, и отдельный ответ на вопрос, и приёмку. При локальном отказе запрещены все три. */
function fakeApi() {
  const job: JobInfo = {
    id: 'fixture-job',
    kind: 'submit',
    title: 'Отправка запроса',
    status: 'running',
    startedAt: '2026-10-27T10:00:00Z',
    finishedAt: null,
    code: null,
    log: '',
    steps: []
  };
  const submit = vi.fn().mockResolvedValue(job);
  const decide = vi.fn().mockResolvedValue(undefined);
  const accept = vi.fn().mockResolvedValue({ ...job, kind: 'accept' });
  return { api: { production: { submit, decide, accept } } as unknown as Api, submit, decide, accept, job };
}

/** Сверяем решение отдельно от сообщения. Ошибка с правильным текстом не должна скрывать запись или порчу формы. */
async function expectRefusal(reason: keyof typeof productionTexts.decisions, input: object, action: (api: Api) => Promise<unknown>) {
  const { api, submit, decide, accept } = fakeApi();
  const before = structuredClone(input);
  const pending = action(api);
  await expect(pending).rejects.toMatchObject({ reason });
  await expect(pending).rejects.toBeInstanceOf(Error);
  await expect(pending).rejects.toHaveProperty('message', productionTexts.decisions[reason]);
  expect(input).toStrictEqual(before);
  expect(submit).not.toHaveBeenCalled();
  expect(decide).not.toHaveBeenCalled();
  expect(accept).not.toHaveBeenCalled();
}

describe('подтверждение запроса производства', () => {
  it('передаёт показанные SHA и token одной отправке управляемого пакета', async () => {
    const { api, submit, decide, accept, job } = fakeApi();
    expect(await sendConfirmedRequest(api, '/fixture/project', fixture(), 'shown-quote-token')).toBe(job);
    expect(submit).toHaveBeenCalledExactlyOnceWith('/fixture/project', '/fixture/package', 'shown-sha', 'shown-question-token', 'shown-quote-token');
    expect(decide).not.toHaveBeenCalled();
    expect(accept).not.toHaveBeenCalled();
  });

  it('передаёт согласие на неизвестную цену только для показанной оценки', async () => {
    const { api, submit, decide, accept, job } = fakeApi();
    expect(await sendConfirmedRequest(api, '/fixture/project', fixture(), 'shown-quote-token', 'shown-quote-token')).toBe(job);
    expect(submit).toHaveBeenCalledExactlyOnceWith(
      '/fixture/project',
      '/fixture/package',
      'shown-sha',
      'shown-question-token',
      'shown-quote-token',
      'shown-quote-token'
    );
    expect(decide).not.toHaveBeenCalled();
    expect(accept).not.toHaveBeenCalled();
  });

  it('отклоняет согласие от предыдущей оценки до обращения к API', async () => {
    const pkg = fixture();
    await expectRefusal('consentMismatch', pkg, (api) => sendConfirmedRequest(api, '/fixture/project', pkg, 'new-quote-token', 'old-quote-token'));
  });

  it.each([[], ['shown-quote-token']] as const)('при сбое отправки сохраняет ошибку без повтора и повторного согласования (случай %#)', async (...consent) => {
    const { api, submit, decide, accept } = fakeApi();
    const failure = new Error('Не удалось отправить запрос.');
    submit.mockRejectedValueOnce(failure);
    const pkg = fixture();
    const before = structuredClone(pkg);
    await expect(sendConfirmedRequest(api, '/fixture/project', pkg, 'shown-quote-token', ...consent)).rejects.toBe(failure);
    expect(submit).toHaveBeenCalledExactlyOnceWith(
      '/fixture/project',
      '/fixture/package',
      'shown-sha',
      'shown-question-token',
      'shown-quote-token',
      ...consent
    );
    expect(pkg).toStrictEqual(before);
    expect(decide).not.toHaveBeenCalled();
    expect(accept).not.toHaveBeenCalled();
  });

  it('отправляет через приложение пакет без ожидающего вопроса', async () => {
    const { api, submit, decide, accept } = fakeApi();
    await sendConfirmedRequest(api, '/fixture/project', fixture({ pendingDecision: null }), 'shown-quote-token');
    expect(submit).toHaveBeenCalledExactlyOnceWith('/fixture/project', '/fixture/package', 'shown-sha', 'shown-question-token', 'shown-quote-token');
    expect(decide).not.toHaveBeenCalled();
    expect(accept).not.toHaveBeenCalled();
  });

  it('при отсутствии запроса и оценки сначала требует показанный запрос', async () => {
    const pkg = fixture({ request: null });
    await expectRefusal('requestHashMissing', pkg, (api) => sendConfirmedRequest(api, '/fixture/project', pkg));
  });

  it('отклоняет запрос без хеша даже с подтверждённой оценкой', async () => {
    const pkg = fixture();
    pkg.request!.sha256 = null;
    await expectRefusal('requestHashMissing', pkg, (api) => sendConfirmedRequest(api, '/fixture/project', pkg, 'shown-quote-token'));
  });

  it('запрещает отправку приложения без подтверждённой оценки', async () => {
    const pkg = fixture();
    await expectRefusal('quoteRequired', pkg, (api) => sendConfirmedRequest(api, '/fixture/project', pkg));
  });

  it('разделяет замечания по пакету и версии вопроса', () => {
    const first = fixture();
    expect(decisionNoteKey(first)).not.toBe(decisionNoteKey(fixture({ dir: '/fixture/other-package' })));
    expect(decisionNoteKey(first)).not.toBe(decisionNoteKey(fixture({ decisionToken: 'new-question-token' })));
    expect(decisionNoteKey(first)).toBe(decisionNoteKey(fixture()));
  });
});

describe('показанный результат', () => {
  it('приёмка передаёт токен показанного результата поверх старого значения формы', async () => {
    const { api, accept, submit, decide } = fakeApi();
    const target = { shot: 'S01', dir: '/fixture/package', fps: 30, resultToken: 'shown-result-token' };
    const options: AcceptOptions = { mode: 'full', expectedResultToken: 'old-form-token' };
    await acceptShownResult(api, '/fixture/project', target, options);
    expect(accept).toHaveBeenCalledExactlyOnceWith('/fixture/project', 'S01', '/fixture/package', { mode: 'full', expectedResultToken: 'shown-result-token' });
    expect(options.expectedResultToken).toBe('old-form-token');
    expect(submit).not.toHaveBeenCalled();
    expect(decide).not.toHaveBeenCalled();
  });

  it.each([undefined, 'old-form-token'])('без токена показанных оригиналов не принимает результат с токеном формы %s', async (expectedResultToken) => {
    const target: AcceptTarget = { shot: 'S01', dir: '/fixture/package', fps: 30 };
    const options: AcceptOptions = expectedResultToken ? { mode: 'full', expectedResultToken } : { mode: 'full' };
    await expectRefusal('resultUnconfirmed', { target, options }, (api) => acceptShownResult(api, '/fixture/project', target, options));
  });
});

describe('выбор пакета после сохранения в очередь', () => {
  it('находит сохранённый запрос после переименования папки попытки в ID плана', () => {
    const original = fixture({ dir: '/fixture/batches/attempt-01' });
    const parked = { ...original, dir: '/fixture/plan/awaiting/S01', relative: 'plan/awaiting/S01' };
    const latest = fixture({ dir: '/fixture/batches/attempt-02' });
    const view = { shots: [{ id: original.shot, packages: [latest, parked] }] } as ProductionView;
    expect(relocatedPackage(original, view)).toBe(parked);
  });
  it('не угадывает пакет при неоднозначном переносе или замене запроса', () => {
    const original = fixture({ dir: '/fixture/batches/attempt-01' });
    const first = { ...original, dir: '/fixture/awaiting/S01', relative: 'plan/awaiting/S01' };
    const second = { ...original, dir: '/fixture/awaiting/duplicate', relative: 'plan/awaiting/duplicate' };
    expect(relocatedPackage(original, { shots: [{ id: original.shot, packages: [first, second] }] } as ProductionView)).toBeNull();
    expect(
      relocatedPackage(original, {
        shots: [{ id: original.shot, packages: [{ ...first, request: { ...first.request!, sha256: 'different' } }] }]
      } as ProductionView)
    ).toBeNull();
  });
  it('не выбирает похожую рабочую попытку вместо очереди и не сопоставляет отсутствующий SHA', () => {
    const original = fixture();
    expect(relocatedPackage(original, { shots: [{ id: original.shot, packages: [original] }] } as ProductionView)).toBeNull();
    const missing = fixture({ request: { ...original.request!, sha256: null } });
    expect(relocatedPackage(missing, { shots: [{ id: original.shot, packages: [missing] }] } as ProductionView)).toBeNull();
  });
  it('показывает неотправленную очередь на обеих ОС и убирает уже отправленный запрос', () => {
    const queued = fixture({ relative: 'plan/awaiting/S01' });
    expect(isQueuedPackage(queued)).toBe(true);
    expect(isQueuedPackage({ ...queued, relative: 'plan\\awaiting\\S01' })).toBe(true);
    expect(isQueuedPackage({ ...queued, request: { ...queued.request!, attemptStatus: 'submitted' } })).toBe(false);
    expect(isQueuedPackage(fixture())).toBe(false);
  });
});

describe('замена принятого комплекта и папка новой попытки', () => {
  const target = { shot: 'M45', dir: '/p/plan/batches/M45-attempt-02', fps: 30, resultToken: 'token', hasAsset: true };

  it.each([undefined, false])('сохраняет комплект без явного согласия на замену (%s)', async (replaceExisting) => {
    const options: AcceptOptions = replaceExisting === undefined ? { mode: 'full' } : { mode: 'full', replaceExisting };
    await expectRefusal('replacementRequired', { target, options }, (api) => acceptShownResult(api, '/p', target, options));
  });

  it('с явным согласием запускает замену ровно один раз', async () => {
    const { api, accept, submit, decide } = fakeApi();
    await acceptShownResult(api, '/p', target, { mode: 'full', replaceExisting: true });
    expect(accept).toHaveBeenCalledExactlyOnceWith('/p', 'M45', target.dir, { mode: 'full', replaceExisting: true, expectedResultToken: 'token' });
    expect(submit).not.toHaveBeenCalled();
    expect(decide).not.toHaveBeenCalled();
  });

  it('берёт папку новой попытки из последнего JSON журнала повтора', () => {
    const log = [
      '$ новая попытка без отправки M45 --json',
      '{"shot": "M45", "package": "/p/plan/batches/M45-attempt-01", "retry_of": null}',
      'Предупреждение: промпт длинный',
      '{"shot": "M45", "package": "/p/plan/batches/M45-attempt-02", "retry_of": "plan/batches/M45-attempt-01"}'
    ].join('\n');
    expect(regeneratedPackage(log)).toBe('/p/plan/batches/M45-attempt-02');
    expect(regeneratedPackage('Шаг завершился с кодом 3')).toBeNull();
    expect(regeneratedPackage('{"package": 7}')).toBeNull();
  });
});

describe('проба стыков', () => {
  it('берёт соседей по шкале, а на краях только одного соседа', () => {
    const view = {
      shots: ['M01', 'M02', 'M03', 'M04'].map((id) => ({ id })),
      broken: [],
      problems: [],
      tools: { providers: { test: true } }
    } as unknown as ProductionView;
    expect(reviewShots(view, 'M02')).toEqual(['M01', 'M02', 'M03']);
    expect(reviewShots(view, 'M01')).toEqual(['M01', 'M02']);
    expect(reviewShots(view, 'M04')).toEqual(['M03', 'M04']);
    expect(reviewShots(view, 'M99')).toEqual(['M99']);
  });

  it('маршрут пробы ставит на дорожку результат показанной попытки относительным путём проекта', () => {
    const view = {
      shots: ['M44', 'M45', 'M46'].map((id) => ({ id })),
      broken: [],
      problems: [],
      tools: { providers: { test: true } }
    } as unknown as ProductionView;
    const pkg = { shot: 'M45', request: { downloads: ['/p/clip/plan/batches/M45-attempt-01/request/original.mp4'] } } as unknown as PackageView;
    expect(reviewMontageRoute(view, pkg, '/p/clip')).toBe(
      `/project/montage?shots=M44,M45,M46&source=${encodeURIComponent('M45:plan/batches/M45-attempt-01/request/original.mp4')}`
    );
    expect(reviewMontageRoute(view, { shot: 'M45', request: { downloads: [] } } as unknown as PackageView, '/p/clip')).toBe(
      '/project/montage?shots=M44,M45,M46'
    );
  });
});

describe('участок приёмки по умолчанию', () => {
  it('целиком — только при совпадении длины оригинала с окном плана', () => {
    expect(defaultAcceptOptions({ shot: 'M08', dir: '/p', fps: 30, windowFrames: 90, originalFrames: 90 }).mode).toBe('full');
    // Оригинал 3 с при окне 3,1 с: тот же участок и удержание последнего кадра на недостающие кадры.
    expect(defaultAcceptOptions({ shot: 'M08', dir: '/p', fps: 30, windowFrames: 93, originalFrames: 90 })).toMatchObject({
      mode: 'cut',
      cutStart: 0,
      cutEnd: 3,
      holdLast: 3
    });
    expect(defaultAcceptOptions({ shot: 'M08', dir: '/p', fps: 30, windowFrames: 60, originalFrames: 90 })).toMatchObject({
      mode: 'cut',
      cutEnd: 2,
      holdLast: 0
    });
    // Окно 155 кадров — конец секундами кадра до тысячных, а не 5,166666666666667.
    expect(defaultAcceptOptions({ shot: 'M08', dir: '/p', fps: 30, windowFrames: 155, originalFrames: 181 }).cutEnd).toBe(5.167);
  });
});

describe('withResultMedia', () => {
  const target = { shot: 'M03', dir: '/p', fps: 30, windowFrames: 175, originalFrames: 180 };
  it('своё видео другого кадра принимается участком по окну, длина — из видео', () => {
    const exact = withResultMedia(target, { seconds: 4, width: 1280, height: 720, frameRate: '30000/1001' });
    expect(exact).toMatchObject({ originalFrames: 120, frameMismatch: { width: 1280, height: 720, frameRate: '30000/1001' } });
    expect(defaultAcceptOptions(exact)).toMatchObject({ mode: 'cut', cutStart: 0, cutEnd: 4, holdLast: 55 });
  });
  it('видео в кадре и частоте проекта с длиной окна остаётся «целиком»', () => {
    const exact = withResultMedia(target, { seconds: 175 / 30, width: 1920, height: 1080, frameRate: '30/1' });
    expect(exact.frameMismatch).toBeUndefined();
    expect(defaultAcceptOptions(exact).mode).toBe('full');
  });
  it('без сведений ffprobe цель не меняется', () => {
    expect(withResultMedia(target, null)).toBe(target);
  });
});

// Номер задаём независимо от разбора имени папки. Подпись одна для предупреждения, выбора оригинала и очистки.
const firstLabel = productionTexts.planPath.attempt({ number: '1' });
const secondLabel = productionTexts.planPath.attempt({ number: '2' });

describe('непринятые результаты других попыток', () => {
  it('называет скачанные непринятые результаты, отмечает оплаченные и пропускает выбранную попытку', () => {
    const paid = fixture({
      dir: '/p/01',
      relative: 'plan/batches/S01-attempt-01',
      stage: 'downloaded',
      request: { attemptStatus: 'downloaded', generationId: 'gen-1', creditsConsumed: 60 } as PackageView['request']
    });
    const own = fixture({
      dir: '/p/02',
      relative: 'plan/batches/S01-attempt-02',
      stage: 'downloaded',
      request: { attemptStatus: 'downloaded', generationId: null, creditsConsumed: null } as PackageView['request']
    });
    const prepared = fixture({ dir: '/p/03', relative: 'plan/batches/S01-attempt-03', stage: 'request_choice' });
    const accepted = { ...paid, dir: '/p/04', relative: 'plan/batches/S01-attempt-04', stage: 'accepted' };
    const packages = [paid, own, prepared, accepted];
    const before = structuredClone(packages);
    const marked = productionTexts.ownVideo.unacceptedAttempt({ label: firstLabel, paid: true });
    // Отметка об оплате обязана отличать генерацию от своего видео и сохранять номер попытки.
    expect(marked).toContain(firstLabel);
    expect(marked.replace(firstLabel, '').trim()).not.toBe('');
    expect(unacceptedResults(packages)).toBe(`${marked}, ${secondLabel}`);
    expect(unacceptedResults(packages, '/p/02')).toBe(marked);
    expect(unacceptedResults([prepared])).toBeNull();
    expect(unacceptedResults([accepted])).toBeNull();
    expect(packages).toStrictEqual(before);
  });

  it.each([
    { generationId: 'gen-1', creditsConsumed: null },
    { generationId: null, creditsConsumed: 60 },
    { generationId: null, creditsConsumed: 0 }
  ])('учитывает номер задания и списание независимо ($generationId, $creditsConsumed)', (payment) => {
    const path = '/p/01/original.mp4';
    const paid = fixture({ stage: 'downloaded', request: { ...fixture().request!, attemptStatus: 'downloaded', downloads: [path], ...payment } });
    expect(unacceptedResults([paid])).toBe(productionTexts.ownVideo.unacceptedAttempt({ label: firstLabel, paid: true }));
    expect(attemptOriginals([paid])).toEqual([{ label: firstLabel, path, paid: true }]);
  });
});

describe('оплаченные попытки, которые удалит приёмка', () => {
  it('называет попытку, что в ней оплачено и цену; суммы разных единиц не складываются, неизвестная часть — нижняя граница', () => {
    const attempts = [
      {
        dir: '/p/01',
        relative: 'plan/batches/S01-attempt-01',
        paidVideo: true,
        uploadedVideo: false,
        paidImages: 1,
        totals: [{ provider: 'test', unit: 'credits', amount: 45.5 }],
        unknown: false
      },
      { dir: '/p/02', relative: 'plan/batches/S01-attempt-02', paidVideo: false, uploadedVideo: true, paidImages: 0, totals: [], unknown: true },
      {
        dir: '/p/q',
        relative: 'plan/awaiting/S01',
        paidVideo: true,
        uploadedVideo: true,
        paidImages: 0,
        totals: [
          { provider: 'test', unit: 'credits', amount: 20 },
          { provider: null, unit: 'RUB', amount: 300 }
        ],
        unknown: true
      }
    ];
    const before = structuredClone(attempts);
    // В предупреждении важны сами слова о нижней границе и неизвестной сумме, состав потерь и единицы цены.
    const expected = [
      { label: firstLabel, parts: 'оригинал генерации, 1 оплаченная опора', price: '45,5 кредита' },
      { label: secondLabel, parts: 'загруженное видео', price: 'сумма неизвестна' },
      { label: 'plan/awaiting/S01', parts: 'оригинал генерации, загруженное видео', price: 'не меньше 20 кредитов + 300 ₽' }
    ];
    const lines = cleanupLines(attempts);
    expect(lines).toEqual(expected.map(productionTexts.acceptResultDialog.cleanupItem));
    // Даже если шаблон потеряет подстановку, в каждой готовой строке должны остаться все три значения.
    expected.forEach(({ label, parts, price }, index) => {
      expect(lines[index]).toContain(label);
      expect(lines[index]).toContain(parts);
      expect(lines[index]).toContain(price);
    });
    expect(attempts).toStrictEqual(before);
  });
});

describe('оригиналы попыток для своего видео', () => {
  it('берёт скачанный MP4 каждой попытки, кроме заменяемой, и отмечает оплаченные', () => {
    const paid = fixture({
      dir: '/p/01',
      relative: 'plan/batches/S01-attempt-01',
      request: {
        kind: 'video',
        generationId: 'gen-1',
        creditsConsumed: 60,
        downloads: ['/p/01/request-01/notes.txt', '/p/01/request-01/original.mp4']
      } as PackageView['request']
    });
    const own = fixture({
      dir: '/p/02',
      relative: 'plan/batches/S01-attempt-02',
      request: { generationId: null, creditsConsumed: null, downloads: ['/p/02/request-01/phone.MP4'] } as PackageView['request']
    });
    const image = fixture({
      dir: '/p/03',
      relative: 'plan/batches/S01-attempt-03',
      request: { kind: 'image', generationId: 'gen-3', creditsConsumed: 5, downloads: ['/p/03/frame.png'] } as PackageView['request']
    });
    const empty = fixture({ dir: '/p/04', relative: 'plan/batches/S01-attempt-04', request: { downloads: [] } as unknown as PackageView['request'] });
    const packages = [paid, own, image, empty];
    const before = structuredClone(packages);
    const phone = { label: secondLabel, path: '/p/02/request-01/phone.MP4', paid: false };
    expect(attemptOriginals(packages)).toEqual([{ label: firstLabel, path: '/p/01/request-01/original.mp4', paid: true }, phone]);
    expect(attemptOriginals(packages, '/p/01')).toEqual([phone]);
    expect(packages).toStrictEqual(before);
  });
});

describe('прежний участок для «Изменить участок»', () => {
  const shot = (edit: Partial<NonNullable<NonNullable<ShotProduction['asset']>['edit']>>): ShotProduction =>
    ({
      id: 'M30',
      asset: {
        dir: '/p/assets/shots/M30',
        video: '/p/assets/shots/M30/video.mp4',
        original: '/p/assets/shots/M30/original.mp4',
        edit: {
          fps: 30,
          frames: 120,
          duration: 4,
          sourceInterval: [1, 4],
          stillAt: null,
          speed: '1',
          speedParts: [],
          holdFirst: 0,
          holdLast: 0,
          note: '',
          ...edit
        }
      }
    }) as ShotProduction;
  it('длина оригинала комплекта переводится в кадры проекта, кадр и частота не сверяются', () => {
    const target = recutTargetFor(shot({}), 30);
    expect(withKitMedia(target, { seconds: 5.042, width: 1080, height: 1920, frameRate: '24/1' })).toEqual({ ...target, originalFrames: 151 });
    expect(withKitMedia(target, { seconds: 0, width: 0, height: 0, frameRate: '' })).toBe(target);
  });
  it('скорость из манифеста точной дробью подставляется десятичной', () => {
    expect(recutOptionsFor(shot({ speed: '9/10' }), 30)).toMatchObject({ speed: '0.9' });
  });
  it('части скорости подставляются секундами оригинала, без общей скорости', () => {
    const options = recutOptionsFor(
      shot({
        speed: '3/4',
        speedParts: [
          { start: 1, end: 2, speed: '1/2' },
          { start: 2, end: 4, speed: '1' }
        ]
      }),
      30
    );
    expect(options?.speed).toBeUndefined();
    expect(options?.speedParts).toEqual([
      { end: 2, speed: '0.5' },
      { end: 4, speed: '1' }
    ]);
  });
});
