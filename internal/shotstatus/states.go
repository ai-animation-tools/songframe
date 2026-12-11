package shotstatus

// BrokenPackage — распознанная папка попытки с отсутствующими или повреждёнными документами.
// Path отсчитывается от корня проекта; Reason объясняет проблему без запуска медиаинструментов.
type BrokenPackage struct {
	Shot   string
	Path   string
	Reason string
}

// ShotState — общий лёгкий статус плана для производства и инструмента shot_status.
// SelectedPath указывает наиболее свежую попытку с вопросом, а без вопросов — последнюю по
// времени workflow.json; PendingPath пуст, если открытых вопросов нет. Все пути относительные.
// Глубокие проверки материалов и запреты действий принадлежат сервису производства.
type ShotState struct {
	State        string
	SelectedPath string
	PendingPath  string
	Produced     bool
	Accepted     bool
	Broken       []BrokenPackage
}

// Snapshot — статусы планов и все распознанные повреждённые папки, в том числе вне реестра.
// Один снимок обслуживает страницу производства и CLI без повторного обхода документов.
type Snapshot struct {
	States map[string]ShotState
	Broken []BrokenPackage
}

// ReadSnapshot читает единый снимок collect: рабочие документы, актуальность постановки и
// правило приёмки. Не запускает процессы, не строит карточки и не вычисляет production-токены медиа.
func ReadSnapshot(root string) (Snapshot, error) {
	snapshot, err := collect(root)
	if err != nil {
		return Snapshot{}, err
	}
	return Snapshot{States: snapshot.states, Broken: snapshot.broken}, nil
}

// ReadStates возвращает те же статусы и выбор попытки, что таблица и JSON shot_status.
// Полная диагностика распознанных папок, включая не привязанные к плану, доступна в ReadSnapshot.
func ReadStates(root string) (map[string]ShotState, error) {
	snapshot, err := ReadSnapshot(root)
	return snapshot.States, err
}

// resolveState сводит уже отсортированные попытки и результат приёмки. Незакрытый вопрос старой
// попытки сохраняет приоритет показа; готовый комплект сохраняет приоритет статуса. Повреждение
// любого рабочего документа не маскируется наличием другой исправной попытки.
func resolveState(accepted string, own []*pkg) (ShotState, *pkg) {
	result := ShotState{State: "planned", Produced: len(own) > 0 || accepted != "", Accepted: accepted != "", Broken: []BrokenPackage{}}
	var selected *pkg
	if len(own) > 0 {
		selected = own[0]
		result.State = "progress"
	}
	for _, attempt := range own {
		if result.PendingPath == "" && attempt.hasPending {
			selected = attempt
			result.PendingPath = attempt.path
		}
		if attempt.broken != "" {
			shot, _ := attempt.shot.(string)
			result.Broken = append(result.Broken, BrokenPackage{Shot: shot, Path: attempt.path, Reason: attempt.broken})
		}
		if attempt.outdated && result.State != "unknown" {
			result.State = "outdated"
		}
		if attempt.unknown {
			result.State = "unknown"
		}
	}
	if accepted != "" {
		result.State = accepted
	}
	if selected != nil {
		result.SelectedPath = selected.path
	}
	return result, selected
}
