package app

import (
	"context"
	"errors"
	"log"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"songframe/internal/agents"
	"songframe/internal/covergen"
	"songframe/internal/providers"
	"songframe/internal/referenceimage"
	"songframe/internal/wire"
)

// textImageWindowClosed — applicationTexts.imageWindowClosed.
const textImageWindowClosed = "Окно генерации изображения закрыто."

// NewReferenceImageGenerator связывает генератор референсов с явным выбором провайдера изображений (access), слоем
// провайдеров (платная подготовка через общий адаптер изображений), медиасервером окна (media:
// временная папка сессии изображения разрешается для превью) и декодированием изображений
// средствами Go. Подготовка, проверка цены и отправка выполняются с отменой сессии.
func NewReferenceImageGenerator(access *agents.AccessChecker, layer *providers.Layer, media interface{ AllowRoot(string) error }) *covergen.Generator {
	assert := func(project string) error { return access.AssertSelection(&project, agents.KindImage) }
	options := covergen.Options{
		AllowMedia:      media.AllowRoot,
		AssertSelection: assert,
		ReadImage:       covergen.ReadImage,
		Reference:       true,
		Resume: func(ctx context.Context, reference providers.PreparedRequest) (string, error) {
			media, err := layer.RequirePaidMedia(reference.Provider, "image")
			if err != nil {
				return "", err
			}
			return covergen.ResumePaid(ctx, reference, covergen.PaidOptions{Media: media})
		},
		Prepare: func(ctx context.Context, input covergen.CandidateInput) (*covergen.Candidate, error) {
			return covergen.PrepareProject(ctx, input, covergen.ProjectOptions{
				AssertSelection: assert,
				Paid: func(ctx context.Context, input covergen.CandidateInput, provider string) (*covergen.Candidate, error) {
					// Даже обнаружение и локальная подготовка завершаются до удаления временной сессии при закрытии.
					media, err := layer.RequirePaidMedia(provider, "image")
					if err != nil {
						return nil, err
					}
					return covergen.PreparePaid(ctx, input, covergen.PaidOptions{Media: media})
				},
			})
		},
	}
	return covergen.New(options)
}

// coverRoutes — маршруты referenceImages:*: проверка доступа,
// проект каждой сессии и владелец-окно. Перезагрузка или закрытие окна закрывает его сессии, не
// оставляя непринятые картинки до завершения приложения.
type coverRoutes struct {
	generator *covergen.Generator
	access    *agents.AccessChecker

	mu sync.Mutex
	// owners — сессии по ID окна; watched — окна, на события которых уже подписаны.
	owners  map[uint]map[string]bool
	watched map[uint]bool
	// projects — проект, переданный при создании сессии: им проверяется
	// доступ при подготовке и запуске.
	projects map[string]string
}

// newCoverRoutes создаёт маршруты группы для генератора.
func newCoverRoutes(generator *covergen.Generator, access *agents.AccessChecker) *coverRoutes {
	return &coverRoutes{generator: generator, access: access, owners: map[uint]map[string]bool{}, watched: map[uint]bool{}, projects: map[string]string{}}
}

// window — окно, вызвавшее binding; nil — вызов не из окна (тесты).
func window(ctx context.Context) application.Window {
	if ctx == nil {
		return nil
	}
	value, _ := ctx.Value(application.WindowKey).(application.Window)
	return value
}

// closeOwned закрывает сессии окна при его закрытии и при новой загрузке страницы
// (WindowRuntimeReady после первой): у перезагруженной страницы прежних сессий нет.
func (r *coverRoutes) closeOwned(windowID uint) {
	r.mu.Lock()
	owned := r.owners[windowID]
	delete(r.owners, windowID)
	ids := make([]string, 0, len(owned))
	for id := range owned {
		ids = append(ids, id)
		delete(r.projects, id)
	}
	r.mu.Unlock()
	for _, id := range ids {
		go func() {
			if err := r.generator.Close(id); err != nil {
				log.Printf("Не удалось очистить временное изображение: %v", err)
			}
		}()
	}
}

// own запоминает сессию за окном и при первой сессии окна подписывается на его закрытие и
// перезагрузку страницы.
func (r *coverRoutes) own(owner application.Window, id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if owner == nil {
		return
	}
	windowID := owner.ID()
	if r.owners[windowID] == nil {
		r.owners[windowID] = map[string]bool{}
	}
	r.owners[windowID][id] = true
	if r.watched[windowID] {
		return
	}
	r.watched[windowID] = true
	owner.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) { r.closeOwned(windowID) })
	owner.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) { r.closeOwned(windowID) })
}

// create — маршрут create: доступ к провайдеру изображений проекта, затем сессия окна.
func (r *coverRoutes) create(ctx context.Context, project, prompt string, input *referenceimage.GenerationInput) (covergen.Session, error) {
	selected := project
	if err := r.access.RequireAccess(ctx, &selected, agents.KindImage); err != nil {
		return covergen.Session{}, err
	}
	if ctx != nil && ctx.Err() != nil {
		return covergen.Session{}, errors.New(textImageWindowClosed)
	}
	session, err := r.generator.Create(project, prompt, input)
	if err != nil {
		return covergen.Session{}, err
	}
	r.own(window(ctx), session.ID)
	r.mu.Lock()
	r.projects[session.ID] = project
	r.mu.Unlock()
	return wire.Fill(session), nil
}

// sessionProject — проект сессии для проверки доступа; nil — сессия неизвестна (тогда отказ
// даёт сама проверка выбора или генератор).
func (r *coverRoutes) sessionProject(id string) *string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if project, ok := r.projects[id]; ok {
		return &project
	}
	return nil
}

// prepare — маршрут prepare: доступ, затем подготовка следующей попытки и цены без отправки.
func (r *coverRoutes) prepare(ctx context.Context, id string, place agents.Place) (covergen.Session, error) {
	if err := r.access.RequireAccess(ctx, r.sessionProject(id), agents.KindImage); err != nil {
		return covergen.Session{}, err
	}
	return wire.Done(r.generator.Prepare(id, &place))
}

// generate — маршрут generate: доступ, затем запуск по согласию на показанный запрос.
func (r *coverRoutes) generate(ctx context.Context, id, requestSha string, approval *covergen.Approval) (covergen.Session, error) {
	if err := r.access.RequireAccess(ctx, r.sessionProject(id), agents.KindImage); err != nil {
		return covergen.Session{}, err
	}
	return wire.Done(r.generator.Generate(id, requestSha, approval))
}

// close — маршрут close: сессия больше не принадлежит окну и закрывается с ожиданием работы.
func (r *coverRoutes) close(ctx context.Context, id string) error {
	r.mu.Lock()
	if owner := window(ctx); owner != nil {
		delete(r.owners[owner.ID()], id)
	}
	delete(r.projects, id)
	r.mu.Unlock()
	return r.generator.Close(id)
}
