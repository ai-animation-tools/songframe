package production

import (
	"context"
	"errors"

	"songframe/internal/dynvalue"
	"songframe/internal/mediaproviders"
	"songframe/internal/projectfile"
)

// savedRequest проверяет общие для отправки и получения сведения о сервисе.
func savedRequest(project, packageDir string) (*Request, error) {
	view, err := ReadPackage(project, packageDir)
	if err != nil {
		return nil, err
	}
	if view == nil || view.Request == nil {
		return nil, errors.New(textSavedRequestRequired)
	}
	request := view.Request
	if request.Provider == nil || *request.Provider == "" {
		return nil, errors.New(textRequestProviderMissing)
	}
	return request, nil
}

// localResult отличает обрыв после записи оригинала от получения по номеру заказа.
func (r *Request) localResult() bool {
	return r.ManualResult && (r.GenerationID == nil || *r.GenerationID == "") && r.AttemptStatus != nil && *r.AttemptStatus == "downloaded"
}

// RetrievalProvider возвращает исходный сервис, если для получения ещё нужна сеть.
func RetrievalProvider(project, packageDir string) (string, error) {
	request, err := savedRequest(project, packageDir)
	if err != nil {
		return "", err
	}
	// При обрыве между скачиванием и записью этапа watch проверит сохранённые
	// оригиналы с диска, без опроса сервиса и без нового входа.
	if request.AttemptStatus != nil && *request.AttemptStatus == "downloaded" {
		return "", nil
	}
	if !isPaid(request.Provider) {
		return "", errors.New(textRetrieveAdapterMissing(request.Provider))
	}
	id, _ := mediaproviders.Normalize(*request.Provider)
	return id, nil
}

// RequirePackageAccess сверяет текущий выбор перед оценкой, отправкой и возвратом к подтверждению.
func RequirePackageAccess(ctx context.Context, project, packageDir string, require func(ctx context.Context, project, kind string) error) error {
	request, err := savedRequest(project, packageDir)
	if err != nil {
		return err
	}
	kind := mediaproviders.Video
	if request.Kind == "image" {
		kind = mediaproviders.Image
	}
	if err := require(ctx, project, kind); err != nil {
		return err
	}
	settings, err := projectfile.ReadSettings(project)
	if err != nil {
		return err
	}
	generation, _ := dynvalue.Parse(settings.Generation)
	selected, _ := dynvalue.GetPath(generation, kind, "provider").(string)
	if !sameProvider(selected, *request.Provider) {
		return errors.New(textMediaProviderChanged)
	}
	return nil
}
