package applymontage

import (
	"encoding/hex"
	"path/filepath"
	"strings"

	"songframe/internal/projectfs"
	"songframe/internal/toolrt"
)

// Обе ошибки требуют повторного выбора. Первая относится к самому черновику,
// вторая — к расхождению с файлом, который мог измениться уже после выбора.
var (
	errMaterialVersion = valueError("Версия выбранного материала не сохранена. Выберите видео и песню заново в монтаже.")
	errMaterialChanged = valueError("Материал монтажа изменился или недоступен. Выберите его заново.")
)

// draftMaterials перечисляет именно выбранные файлы и их версии. Старый черновик допустим
// в редакторе, но исполнителю не разрешено превращать прежний путь в новый материал.
func draftMaterials(draft *toolrt.Dict) ([]*toolrt.Dict, error) {
	audio := dict(draft.Value("audio"))
	clips, ok := draft.Value("clips").([]any)
	if audio == nil || !ok {
		return nil, valueError(textBadDraft)
	}
	materials := []*toolrt.Dict{audio}
	for _, value := range clips {
		clip := dict(value)
		if clip == nil {
			return nil, valueError(textBadDraft)
		}
		materials = append(materials, clip)
	}
	return materials, nil
}

// materialIdentity проверяет относительный путь и обязательную выбранную версию до
// чтения файлов и любых вызовов медиа-инструментов. Неизвестные/старые версии не обновляются.
func materialIdentity(material *toolrt.Dict) (string, string, error) {
	name, ok := material.Value("path").(string)
	if !ok || name == "" || filepath.IsAbs(name) {
		return "", "", valueError(textRelative)
	}
	for _, part := range pathParts(name) {
		if part == ".." {
			return "", "", valueError(textRelative)
		}
	}
	version, ok := material.Value("source_sha256").(string)
	raw, err := hex.DecodeString(version)
	if !ok || err != nil || len(raw) != 32 || strings.ToLower(version) != version {
		return "", "", errMaterialVersion
	}
	return name, version, nil
}

// verifyDraftMaterials удостоверяет фактические байты каждого выбранного файла под
// общей границей Apply; пути, размер и время изменения не заменяют эту проверку.
func verifyDraftMaterials(root string, draft *toolrt.Dict) error {
	materials, err := draftMaterials(draft)
	if err != nil {
		return err
	}
	for _, material := range materials {
		name, version, err := materialIdentity(material)
		if err != nil {
			return err
		}
		current, err := sha(join(root, name))
		if err != nil || current != version {
			return errMaterialChanged
		}
	}
	return nil
}

// pinDraftMaterials закрепляет выбранные версии в существующем staging Apply.
// Вызывающий ещё удерживает projectfs; остальное дерево и прежний журнал не меняются.
func pinDraftMaterials(root, stage string, draft *toolrt.Dict) error {
	materials, err := draftMaterials(draft)
	if err != nil {
		return err
	}
	for _, material := range materials {
		name, version, err := materialIdentity(material)
		if err != nil {
			return err
		}
		if err := projectfs.CopyVerifiedFile(join(root, name), join(stage, name), version); err != nil {
			return err
		}
	}
	return nil
}
