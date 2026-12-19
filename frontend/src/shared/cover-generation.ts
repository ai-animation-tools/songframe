import type { ReferenceImageGenerationInput } from './reference-image-generation';
import type { PromptLogPlace, ReferenceView } from './types';
import type { MediaProviderId } from './media-providers';

/** Копия опоры, зафиксированная для согласованного запроса изображения. */
export interface GenerationReferenceImage {
  path: string;
  label: string;
  sha256: string;
  bytes: number;
}

export interface CoverGenerationSession {
  id: string;
  prompt: string;
  /** Ракурс сессии сохраняется с использованным промптом. */
  view?: ReferenceView;
  /** Явно выбранные опоры запроса референса. */
  referenceImages?: GenerationReferenceImage[];
  status: 'idle' | 'generating' | 'ready' | 'failed' | 'accepted';
  image: { path: string; width: number; height: number } | null;
  error: string | null;
  provider: MediaProviderId;
  model: string | null;
  preparing: boolean;
  requestSha: string | null;
  /** Новый токен для каждой подготовки: SHA одинакового промпта может совпасть в разных попытках. */
  approvalToken: string | null;
  quote: {
    credits: number | null;
    balance: number | null;
    verdict: 'ok' | 'insufficient_balance' | 'cost_or_balance_unknown';
    fromObservedCharge?: boolean;
    message?: string;
  } | null;
  /** Параметры подготовленного платного запроса в порядке request.json; нет поля — запрос не подготовлен или исполнитель не платный. */
  parameters?: Record<string, unknown>;
}

/** Попытка из архива текущего проекта; problem объясняет запрет получения без новой отправки. */
export interface ImageGenerationArchiveAttempt {
  sessionId: string;
  attemptId: string;
  prompt: string;
  provider: string;
  status: string;
  problem?: string;
  number: number;
}

export interface CoverGenerationApproval {
  approvalToken: string;
  promptConfirmed: true;
  allowUnknownCost?: boolean;
}

export interface ImageGenerationApi {
  /** Чтение выбранных опор также подтверждает, что Go может их передать. */
  inspect(input: ReferenceImageGenerationInput): Promise<GenerationReferenceImage[]>;
  create(project: string, prompt: string, input?: ReferenceImageGenerationInput): Promise<CoverGenerationSession>;
  /** Подготовка следующей попытки и цены не отправляет запрос генерации. */
  prepare(id: string, place?: PromptLogPlace): Promise<CoverGenerationSession>;
  generate(id: string, requestSha: string, approval: CoverGenerationApproval): Promise<CoverGenerationSession>;
  view(id: string): Promise<CoverGenerationSession>;
  close(id: string): Promise<void>;
}
