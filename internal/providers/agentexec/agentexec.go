// Package agentexec задаёт контракты исполнителей провайдера-агента — опор (Executor, Images) и
// изображений референса проекта (CoverRunner); провайдер-агент — тот, чью генерацию исполняет
// программа-агент из реестра (MediaProviderInfo.executor). Пакет-лист: его реализуют адаптеры
// (internal/providers/codex), используют слой провайдеров (internal/providers), генерация
// референсов (internal/covergen) и производство, которое владеет регистрацией кандидатов (Images).
package agentexec

import (
	"context"
	"sync"

	"songframe/internal/agents"
	"songframe/internal/mediaapi"
)

// ImagesRequest — согласованный запуск опор — провайдер, SHA
// запроса и программа-агент с моделью.
type ImagesRequest struct {
	Provider   string
	RequestSha string
	Agent      agents.Settings
}

// Images — интерфейс производства (его владелец): запуск задания опор менеджером
// агентов (StartImages в рабочей папке кандидатов), проверка записи задания (RequestSha — SHA
// согласованного запроса из job.json) и сбор кандидатов завершённого задания.
type Images interface {
	Start(input mediaapi.ImagesInput, request ImagesRequest) (agents.Job, error)
	Collect(job agents.Job) ([]mediaapi.FrameCandidate, error)
	RequestSha(job agents.Job) (string, error)
}

// Prepared — подготовленный запрос опор: SHA согласуется до отправки. Отправка расходует
// именно этот объект. Признак использования живёт вместе с ним.
type Prepared struct {
	Provider   string
	Kind       string
	RequestSha string
	Input      mediaapi.ImagesInput
	References []Reference
	used       bool
}

// Reference — референс запроса: путь внутри проекта и SHA-256 его байтов.
type Reference struct {
	Path   string
	SHA256 string
}

// Permit — подтверждение пользователя для SHA; расходуется одной отправкой (по указателю).
type Permit struct {
	RequestSha string
	used       bool
}

// submissionMu защищает только признаки использования. Одна блокировка позволяет проверить
// и отметить обе стороны вместе, даже если конкурирующие отправки разделяют только одну из них.
var submissionMu sync.Mutex

// Used сообщает, расходовали ли запрос или подтверждение. После проверки файлов вызывающий
// заново проверяет оба признака в Consume.
func (p *Prepared) Used(permit *Permit) bool {
	submissionMu.Lock()
	defer submissionMu.Unlock()
	return p.used || permit.used
}

// Consume расходует запрос и подтверждение вместе, до запуска. Если один из них уже использован,
// второй остаётся пригодным для своей отправки.
func (p *Prepared) Consume(permit *Permit) bool {
	submissionMu.Lock()
	defer submissionMu.Unlock()
	if p.used || permit.used {
		return false
	}
	p.used, permit.used = true, true
	return true
}

// Executor — исполнитель опор провайдера-агента: возможности, подготовка, одноразовая отправка и
// сбор результата задания (в том числе после перезапуска).
type Executor interface {
	Provider() string
	Capabilities(ctx context.Context, project string) mediaapi.Capabilities
	Prepare(input mediaapi.ImagesInput) (*Prepared, error)
	Submit(prepared *Prepared, permit *Permit) (mediaapi.AgentExecutionRef, error)
	CollectJob(job agents.Job) ([]mediaapi.Artifact, error)
}

// Deps — общие зависимости исполнителя опор.
type Deps struct {
	// Images — запуск и сбор заданий опор (производство).
	Images Images
	// Agent — программа-агент провайдера по реестру с моделью из настроек проекта.
	Agent func(model string) (agents.Settings, error)
}

// PurposeReference — назначение «референс проекта»: изображение сохраняется целиком, без
// требований к квадратной обложке.
const PurposeReference = "reference"

// CoverInput — вход исполнителя обложки (владелец — генерация обложек и референсов).
type CoverInput struct {
	// WorkDir — папка попытки <каталог>/image-jobs/<попытка>: опоры и результат. Агент работает
	// в её копии во временном каталоге состояния вне проекта; история заданий туда не пишется.
	WorkDir string
	// Project — проект клипа: от его имени ведётся задание агента и журнал отправок.
	Project string
	// Prompt — финальный промпт пользователя: передаётся агенту дословно в контексте.
	Prompt string
	// Purpose — "" (обложка) или PurposeReference.
	Purpose string
	// Place — место открытия диалога при подготовке этой попытки, только для журнала.
	Place *agents.Place
	// References — закреплённые копии опор; исполнитель передаёт агенту их приватные копии.
	References []mediaapi.ReferenceImage
}

// JournalPlace связывает отправку с местом запуска. Прежние вызовы без места
// сохраняют переход в кастинг для референса и на страницу проекта для обложки.
func (input CoverInput) JournalPlace() agents.Place {
	if input.Purpose != PurposeReference {
		return agents.Place{Page: "project"}
	}
	if input.Place != nil && input.Place.Page != "" {
		return *input.Place
	}
	return agents.Place{Page: "cast"}
}

// CoverRunner — исполнитель обложки и референса проекта.
type CoverRunner interface {
	// Run создаёт одно изображение и возвращает путь результата относительно WorkDir. Отмена ctx
	// останавливает генерацию.
	Run(ctx context.Context, input CoverInput) (string, error)
	// ValidateInput проверяет собственный транспорт до выдачи SHA и токена согласования.
	ValidateInput(input CoverInput) error
}
