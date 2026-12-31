/** Модель отправки проверяет снимок и одноразовую оценку; сервис и списание существуют только в памяти витрины. */
import { useState, useSyncExternalStore } from 'react';
import { Alert, Button, Stack, Typography } from '@mui/material';
import RefreshIcon from '@mui/icons-material/Refresh';
import SendIcon from '@mui/icons-material/Send';
import EditIcon from '@mui/icons-material/Edit';
import { productionTexts } from '@shared/texts/production';
import type { Api } from '@shared/api';
import type { JobInfo, PackageView, ProductionQuote } from '@shared/types';
import type { SavedLookCheck } from '@shared/saved-looks';
import { priceAllowsGeneration } from '@shared/generation-consent';
import { MEDIA_PROVIDERS, registerMediaProviderForTests } from '@shared/media-providers';
import { TEST_PROVIDER, testProviderInfo } from '@shared/testing/media-provider';
import { SendRequestDialog } from '../pages/ProductionPage/components/SendRequestDialog';
import { sendConfirmedRequest } from '../pages/ProductionPage/decisions';
import { deferred } from './hookHarness';
import { storyAccess } from './commonStories';
import { DELIVERY_PROJECT, deliveryJob, deliveryPackage, deliveryQuote, finalPackage } from './deliveryStories';
import { createStoryApi, type StoryOptions } from './storybook';

export interface SendRequestOptions {
  final?: boolean;
  provider?: string;
  video?: { model: string; resolution: string };
  quote?: 'known' | 'observed' | 'unknown' | 'unknownBalance' | 'insufficient' | 'mismatch';
  quotePending?: boolean;
  /** На второй попытке цена неизвестна. Обе оценки возвращает проверка в заданном порядке. */
  switchAttempt?: boolean;
  failQuoteOnce?: boolean;
  failSubmitOnce?: boolean;
  submitPending?: boolean;
  missingSha?: boolean;
  inputs?: 'frames' | 'references' | 'sheet';
  offline?: boolean;
  /** Запрос с сохранёнными образами: разметка провайдера в тексте и список «герой → образ». */
  savedLooks?: boolean;
  /** Итог сверки образов запроса с аккаунтом в оценке (missing блокирует отправку, как Go). */
  lookChecks?: SavedLookCheck[];
  /** Герои с меткой в видеопромпте, чьих образов запрос не несёт: модель запроса образы не принимает. */
  lostLooks?: string[];
}

interface SendModel {
  package: PackageView;
  replies: ReturnType<typeof deferred<void>>[];
  revision(): number;
  subscribe(listener: () => void): () => void;
  quotes: number;
  submissions: number;
  switchAttempt?: boolean;
  changeRequest(): void;
  reset(): void;
}
const models = new WeakMap<Api, SendModel>();

/** Отдаём уже рассчитанный ответ в окно, которое за время ожидания могло смениться. */
export function finishQuote(number: number, error?: Error): void {
  const reply = models.get(window.api)?.replies[number - 1];
  if (!reply) throw new Error('Оценка ещё не запрошена.');
  if (error) reply.reject(error);
  else reply.resolve();
}

export function sendRequestOptions(options: SendRequestOptions = {}): StoryOptions {
  return {
    app: {
      aiAccess: options.offline
        ? { ...storyAccess, video: { ...storyAccess.video, available: false, message: 'Нет сети: восстановите соединение для отправки.' } }
        : storyAccess,
      online: !options.offline
    },
    createApi: () => {
      const listeners = new Set<() => void>();
      const pending = new Set<() => void>();
      const quotes = new Map<string, { quote: ProductionQuote; dir: string; decisionToken?: string }>();
      let disposed = false;
      let version = 0;
      // Номер токена не сбрасывается: старое согласие не может совпасть с новой оценкой после локального сброса.
      let tokenSequence = 0;
      const notify = (): void => {
        version++;
        listeners.forEach((listener) => listener());
      };
      const initial = (attempt = '01'): PackageView => {
        if (options.final) return finalPackage(deliveryPackage());
        const pkg = deliveryPackage(options.inputs === 'references' ? 'image' : 'video', 'prepared', attempt);
        const request = pkg.request!;
        if (options.provider) request.provider = options.provider;
        if (options.video) {
          request.model = options.video.model;
          request.parameters.resolution = options.video.resolution;
        }
        if (options.inputs === 'references') {
          request.command = 'image_to_image';
          request.parameters.imageCount = 3;
          request.inputs = ['story-frame-b.png', 'missing.png', 'story-frame-b.png'].map((name, index) => ({
            slot: `image_${index + 1}`,
            role: 'reference',
            path: `inputs/${name}`,
            imagePath: `${request.dir}/inputs/${name}`
          }));
        } else {
          request.inputs = [{ slot: 'first_image', role: 'first', path: 'inputs/story-frame-a.png', imagePath: `${request.dir}/inputs/story-frame-a.png` }];
          if (options.inputs === 'sheet') {
            pkg.generationMethod = 'sheet';
            pkg.keyframes = [];
            pkg.sheet = { path: pkg.dir + '/story-frame-b.png', notes: 'Черновик описания в попытке' };
            request.sheet = { path: request.inputs[0].path, notes: 'Панно слева задаёт фон.' };
          }
          if (options.inputs === 'frames')
            request.inputs.push({
              slot: 'tail_image',
              role: 'last',
              path: 'inputs/story-frame-b.png',
              imagePath: `${request.dir}/inputs/story-frame-b.png`
            });
        }
        if (options.savedLooks)
          return {
            ...pkg,
            request: {
              ...pkg.request!,
              // Как у адаптера Kling: образы уходят служебной строкой elements, звук исходного видео — отдельным признаком.
              parameters: {
                ...pkg.request!.parameters,
                elements: '[{"id":"328523599662100","bindName":"boat","type":"image"}]',
                keepOriginalSound: false
              },
              promptText: 'Лодка {look:11} плывёт к причалу {look:12}; у причала лодка {look:11} замедляется.',
              savedLooks: [
                { code: 'boat', entity: 'Лодка', look: '11', name: 'Лодка у причала' },
                { code: 'pier', entity: 'Причал', look: '12', name: 'Причал' }
              ]
            }
          };
        if (options.lostLooks) return { ...pkg, request: { ...pkg.request!, lostLooks: [...options.lostLooks] } };
        return options.missingSha ? { ...pkg, request: { ...pkg.request!, sha256: null } } : pkg;
      };
      const model: SendModel = {
        package: initial(),
        replies: [],
        switchAttempt: options.switchAttempt,
        quotes: 0,
        submissions: 0,
        revision: () => version,
        subscribe(listener) {
          listeners.add(listener);
          return () => listeners.delete(listener);
        },
        changeRequest() {
          const pkg = options.switchAttempt ? initial('02') : model.package;
          const files = pkg.request!.inputs.map(({ path, imagePath }) => ({ path, imagePath })).reverse();
          model.package = {
            ...pkg,
            decisionToken: 'e'.repeat(64),
            request: {
              ...pkg.request!,
              inputs: pkg.request!.inputs.map((input, index) => ({ ...input, ...files[index] })),
              sha256: 'f'.repeat(64),
              promptText: 'Камера [отъезжает](от ворот).\n- Оставить вывеску **как есть**.'
            }
          };
          quotes.clear();
          notify();
        },
        reset() {
          model.package = initial();
          model.quotes = 0;
          model.submissions = 0;
          quotes.clear();
          notify();
        }
      };
      const validate = (project: string, dir: string, sha: string, decisionToken?: string): void => {
        if (
          disposed ||
          project !== DELIVERY_PROJECT ||
          dir !== model.package.dir ||
          sha !== model.package.request?.sha256 ||
          decisionToken !== model.package.decisionToken
        ) {
          throw new Error('Снимок запроса изменился: откройте актуальный пакет.');
        }
      };
      const waitPending = async (): Promise<void> => {
        await new Promise<void>((resolve) => pending.add(resolve));
      };
      const session = createStoryApi({
        production: {
          quote: async (project, dir, sha, decisionToken) => {
            validate(project, dir, sha, decisionToken);
            model.quotes++;
            notify();
            if (disposed) throw new Error('История закрыта.');
            if (options.failQuoteOnce && model.quotes === 1) throw new Error('Не удалось получить оценку. Повторите проверку стоимости.');
            const quote = deliveryQuote(model.package, {
              token: `send-story-quote-${++tokenSequence}`,
              ...(options.quote === 'unknown' || (options.switchAttempt && model.quotes === 2)
                ? { credits: null, balance: null, verdict: 'cost_or_balance_unknown' }
                : {}),
              ...(options.quote === 'observed' ? { fromObservedCharge: true, priceInfo: 'По списанию от 22.12.2026. По таблице — 10 кредитов.' } : {}),
              ...(options.quote === 'unknownBalance' ? { balance: null, verdict: 'cost_or_balance_unknown' } : {}),
              ...(options.quote === 'insufficient' ? { balance: 2, verdict: 'insufficient_balance' } : {}),
              ...(options.quote === 'mismatch' ? { requestSha: '0'.repeat(64) } : {}),
              looks: structuredClone(options.lookChecks ?? [])
            });
            // Обновление оценки аннулирует прежний токен даже при неизменном SHA.
            quotes.clear();
            quotes.set(quote.token, { quote, dir, decisionToken });
            if (options.quotePending || options.switchAttempt) {
              const reply = deferred<void>();
              model.replies.push(reply);
              await reply.promise;
            }
            return quote;
          },
          submit: async (project, dir, sha, decisionToken, token, consent) => {
            validate(project, dir, sha, decisionToken);
            const stored = token ? quotes.get(token) : undefined;
            if (!stored || stored.dir !== dir || stored.decisionToken !== decisionToken || stored.quote.requestSha !== sha) {
              throw new Error('Оценка отсутствует или уже использована.');
            }
            if (consent && consent !== token) throw new Error('Согласие относится к другой оценке.');
            if (!priceAllowsGeneration(stored.quote, consent === token)) throw new Error('Стоимость текущего запроса не согласована.');
            if (stored.quote.looks.some((look) => look.status === 'missing')) throw new Error('Образа запроса нет в аккаунте.');
            // Неуспешная отправка тоже потребляет оценку: повтор требует новой проверки и согласия.
            quotes.delete(token!);
            model.submissions++;
            notify();
            if (options.submitPending) await waitPending();
            if (disposed) throw new Error('История закрыта.');
            if (options.failSubmitOnce && model.submissions === 1) throw new Error('Не удалось отправить запрос. Проверьте состояние пакета.');
            model.package = {
              ...model.package,
              stage: 'submitted',
              stageLabel: 'Запрос отправлен',
              pendingDecision: null,
              request: { ...model.package.request!, attemptStatus: 'submitted', generationId: 'demo-video-send-01' }
            };
            notify();
            return deliveryJob('submit', { title: 'Получение результата локального запроса' });
          }
        }
      });
      models.set(session.api, model);
      session.onCleanup(
        registerMediaProviderForTests(TEST_PROVIDER, {
          ...testProviderInfo,
          // Тестовый сервис передаёт образы и подписывает параметры так же, как Kling.
          parameterLabels: MEDIA_PROVIDERS.kling.parameterLabels,
          lookParameter: MEDIA_PROVIDERS.kling.lookParameter
        })
      );
      session.onCleanup(() => {
        disposed = true;
        pending.forEach((resolve) => resolve());
        pending.clear();
        model.replies.forEach((reply) => reply.resolve());
        listeners.clear();
        quotes.clear();
        models.delete(session.api);
      });
      return session;
    }
  };
}

/** Родитель использует рабочее решение sendConfirmedRequest и показывает запуск проверки до результата отправки. */
export function SendRequestStory({ busy = false }: { busy?: boolean }) {
  const model = models.get(window.api);
  if (!model) throw new Error('Для отправки нужна локальная API-сессия истории.');
  useSyncExternalStore(model.subscribe, model.revision);
  const [open, setOpen] = useState(true);
  const [job, setJob] = useState<JobInfo | null>(null);
  const [epoch, setEpoch] = useState(0);
  return (
    <Stack spacing={2}>
      <Typography variant="h6">Отправка подготовленного запроса M02</Typography>
      <Alert severity="info">Локальная демонстрация: запросы в сервис и списания не выполняются.</Alert>
      <Typography data-testid="send-counts">
        Проверок стоимости: {model.quotes}. Попыток отправки: {model.submissions}.
      </Typography>
      {job && <Alert severity="info">{productionTexts.useProductionPage.requestStarted({ shot: model.package.shot })}</Alert>}
      <Stack direction="row" spacing={1} sx={{ flexWrap: 'wrap' }}>
        <Button startIcon={<SendIcon />} onClick={() => setOpen(true)} disabled={!!job}>
          Открыть подтверждение
        </Button>
        <Button
          startIcon={<EditIcon />}
          disabled={!!job}
          onClick={() => {
            model.changeRequest();
            setOpen(true);
          }}
        >
          {model.switchAttempt ? 'Открыть вторую попытку' : 'Открыть изменённый запрос'}
        </Button>
        <Button
          startIcon={<RefreshIcon />}
          onClick={() => {
            model.reset();
            setJob(null);
            setOpen(true);
            setEpoch((value) => value + 1);
          }}
        >
          Сбросить модель
        </Button>
      </Stack>
      <SendRequestDialog
        key={epoch}
        project={DELIVERY_PROJECT}
        pkg={open ? model.package : null}
        busy={busy}
        onClose={() => setOpen(false)}
        onConfirm={async (quoteToken, consentToken) => {
          const next = await sendConfirmedRequest(window.api, DELIVERY_PROJECT, model.package, quoteToken, consentToken);
          if (next) setJob(next);
          setOpen(false);
        }}
      />
    </Stack>
  );
}
