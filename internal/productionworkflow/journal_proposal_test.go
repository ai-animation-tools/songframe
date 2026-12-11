package productionworkflow

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"songframe/internal/dynvalue"
	"songframe/internal/mediaproviders"
	"songframe/internal/projectfs"
)

// proposalJournalFixture — синтетические пакет, предложение и локальный журнал без агентов,
// провайдеров, настоящих изображений и кодеков. Байты предложения содержат null и неизвестное поле.
type proposalJournalFixture struct {
	local, project, target, proposal, journal string
	publication                               *proposalPublication
	existed                                   bool
}

// journalPut пишет только временные файлы и выставляет точные права для проверок восстановления.
func journalPut(t *testing.T, path string, data []byte, mode fs.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

// newProposalJournalFixture создаёт только те файлы, которыми владеет журнал замены пакета.
func newProposalJournalFixture(t *testing.T, existed bool) proposalJournalFixture {
	t.Helper()
	originalIO := journalIO
	t.Cleanup(func() { journalIO = originalIO })
	local, project := t.TempDir(), t.TempDir()
	target := filepath.Join(project, "plan", "batches", "M07-attempt-01")
	path := "plan/batches/proposals/M07.json"
	before := []byte("{\"proposal\":{\"status\":\"ready\"},\"nullable\":null,\"extension\":7}\r\n")
	next := []byte("{\"proposal\":{\"status\":\"applied\"},\"nullable\":null,\"extension\":7}\r\n")
	journalPut(t, filepath.Join(project, "plan", "project.json"), []byte(`{"name":"Журнал на синтетике"}`), 0o644)
	journalPut(t, filepath.Join(project, filepath.FromSlash(path)), before, 0o640)
	journalPut(t, filepath.Join(project, "plan", "batches", "proposals", "candidates", "frame.png"), []byte("копия кандидата без кодека"), 0o640)
	if existed {
		journalPut(t, filepath.Join(target, "workflow.json"), []byte(`{}`), 0o644)
		journalPut(t, filepath.Join(target, "description.md"), []byte("до"), 0o600)
	}
	return proposalJournalFixture{local: local, project: project, target: target,
		proposal: filepath.Join(project, filepath.FromSlash(path)), journal: journalDirectory(local, project, target),
		publication: &proposalPublication{Path: path, Before: before, Next: next, Mode: 0o640}, existed: existed}
}

// changePackage имитирует запись рабочего пакета без инструментов производства.
func (f proposalJournalFixture) changePackage(t *testing.T) error {
	t.Helper()
	journalPut(t, filepath.Join(f.target, "workflow.json"), []byte(`{}`), 0o644)
	journalPut(t, filepath.Join(f.target, "description.md"), []byte("после"), 0o600)
	return nil
}

// assertBefore проверяет обоих участников после отката, в том числе отсутствие нового пакета.
func (f proposalJournalFixture) assertBefore(t *testing.T) {
	t.Helper()
	data, err := os.ReadFile(f.proposal)
	if err != nil || !bytes.Equal(data, f.publication.Before) {
		t.Fatalf("предложение не восстановлено: %q, %v", data, err)
	}
	info, err := os.Stat(f.proposal)
	if err != nil || info.Mode().Perm() != 0o640 {
		t.Fatalf("права предложения не восстановлены: %v, %v", info, err)
	}
	if f.existed {
		data, err := os.ReadFile(filepath.Join(f.target, "description.md"))
		if err != nil || string(data) != "до" {
			t.Fatalf("пакет не восстановлен: %q, %v", data, err)
		}
	} else if _, err := os.Stat(f.target); !os.IsNotExist(err) {
		t.Fatalf("новый пакет остался после отката: %v", err)
	}
	f.assertCandidate(t)
}

// assertCandidate доказывает, что журнал не удаляет копии предложения до фиксации.
func (f proposalJournalFixture) assertCandidate(t *testing.T) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(f.project, "plan", "batches", "proposals", "candidates", "frame.png"))
	if err != nil || string(data) != "копия кандидата без кодека" {
		t.Fatalf("копия кандидата потеряна: %q, %v", data, err)
	}
}

// Успех фиксирует пакет и applied вместе; проверки полного и внешнего снимков выполняются
// до замены и после неё, когда предложение ещё ready. Старый вызов без участника тоже допустим.
func TestJournalProposalPublishesTogether(t *testing.T) {
	for _, existed := range []bool{false, true} {
		t.Run(map[bool]string{false: "новый пакет", true: "существующий пакет"}[existed], func(t *testing.T) {
			f := newProposalJournalFixture(t, existed)
			order := ""
			f.publication.CheckBefore = func() error { order += "before,"; return nil }
			f.publication.CheckAfter = func() error {
				order += "after,"
				data, err := os.ReadFile(f.proposal)
				if err != nil || !bytes.Equal(data, f.publication.Before) {
					t.Fatal("последняя проверка получила уже изменённое предложение")
				}
				return nil
			}
			if err := applyPackage(f.local, f.project, f.target, func() error { order += "apply,"; return f.changePackage(t) }, f.publication); err != nil {
				t.Fatal(err)
			}
			if order != "before,apply,after," {
				t.Fatalf("границы проверок: %s", order)
			}
			data, err := os.ReadFile(f.proposal)
			if err != nil || !bytes.Equal(data, f.publication.Next) {
				t.Fatalf("applied не опубликован: %q, %v", data, err)
			}
			if _, err := os.Stat(filepath.Join(f.journal, "pending.json")); !os.IsNotExist(err) {
				t.Fatalf("намерение отката не снято: %v", err)
			}
			f.assertCandidate(t)
		})
	}
	t.Run("без участника", func(t *testing.T) {
		f := newProposalJournalFixture(t, true)
		if err := applyPackage(f.local, f.project, f.target, func() error {
			record, err := readPending(filepath.Join(f.journal, "pending.json"))
			if err != nil || record.Proposal != nil || record.PackageBackupFiles != nil {
				t.Fatalf("обычный журнал получил участника: %+v, %v", record, err)
			}
			if record.tree().Value("proposal") != dynvalue.Undefined || record.tree().Value("packageBackupFiles") != dynvalue.Undefined {
				t.Fatal("необязательные поля записаны без участника")
			}
			return f.changePackage(t)
		}); err != nil {
			t.Fatal(err)
		}
	})
}

// Ошибка пакета, внешней проверки, записи applied или снятия pending возвращает обоих участников
// к резервам. Отказ восстановления сохраняет журнал, а повторное открытие завершает откат.
func TestJournalProposalFailuresRestoreTogether(t *testing.T) {
	for _, failure := range []string{"пакет", "внешний снимок", "запись applied", "снятие pending", "повторный отказ снятия", "отказ восстановления"} {
		t.Run(failure, func(t *testing.T) {
			f := newProposalJournalFixture(t, true)
			originalIO := journalIO
			calls := 0
			if failure == "внешний снимок" {
				f.publication.CheckAfter = func() error { return errors.New("внешний вход изменён") }
			}
			if failure == "запись applied" || failure == "отказ восстановления" {
				journalIO.writeProposal = func(path string, data []byte, mode fs.FileMode) error {
					calls++
					if calls == 1 || failure == "отказ восстановления" {
						return errors.New("отказ записи предложения")
					}
					return originalIO.writeProposal(path, data, mode)
				}
			}
			if failure == "снятие pending" || failure == "повторный отказ снятия" {
				journalIO.removePending = func(path string) error {
					calls++
					if calls == 1 || failure == "повторный отказ снятия" {
						return errors.New("отказ снятия журнала")
					}
					return os.Remove(path)
				}
			}
			err := applyPackage(f.local, f.project, f.target, func() error {
				f.changePackage(t)
				if failure == "пакет" {
					return errors.New("отказ изменения пакета")
				}
				return nil
			}, f.publication)
			if err == nil {
				t.Fatal("нет отказа публикации")
			}
			f.assertBefore(t)
			journalIO = originalIO
			if err := RecoverProject(f.local, f.project); err != nil {
				t.Fatal(err)
			}
			f.assertBefore(t)
			if _, err := os.Stat(filepath.Join(f.journal, "pending.json")); !os.IsNotExist(err) {
				t.Fatalf("восстановление не сняло журнал: %v", err)
			}
		})
	}
}

// crashProposalApply изображает остановку процесса через panic: production-код не запускает
// откат на panic, и очередное открытие видит ровно сохранённое намерение восстановления.
func crashProposalApply(t *testing.T, f proposalJournalFixture, afterProposal bool) {
	t.Helper()
	original := journalIO.afterProposalWrite
	defer func() { journalIO.afterProposalWrite = original }()
	if afterProposal {
		journalIO.afterProposalWrite = func() { panic("обрыв после applied") }
	}
	defer func() {
		if recover() == nil {
			t.Fatal("не достигнута граница обрыва")
		}
	}()
	_ = applyPackage(f.local, f.project, f.target, func() error {
		f.changePackage(t)
		if !afterProposal {
			panic("обрыв после пакета")
		}
		return nil
	}, f.publication)
}

// Обрыв до и после записи applied восстанавливает ready и прежний пакет, новый пакет удаляется.
func TestJournalProposalCrashRecovery(t *testing.T) {
	for _, existed := range []bool{false, true} {
		for _, afterProposal := range []bool{false, true} {
			t.Run(map[bool]string{false: "новый", true: "прежний"}[existed]+map[bool]string{false: " до applied", true: " после applied"}[afterProposal], func(t *testing.T) {
				f := newProposalJournalFixture(t, existed)
				crashProposalApply(t, f, afterProposal)
				if _, err := readPending(filepath.Join(f.journal, "pending.json")); err != nil {
					t.Fatalf("обрыв потерял читаемый журнал: %v", err)
				}
				if err := RecoverProject(f.local, f.project); err != nil {
					t.Fatal(err)
				}
				f.assertBefore(t)
			})
		}
	}
}

// Повреждённый резерв любого участника и внешняя правка предложения останавливают восстановление
// до первой замены. После восстановления исходных доказательств повторное открытие завершает откат.
func TestJournalProposalRecoveryValidatesBothReserves(t *testing.T) {
	for _, damage := range []string{"резерв предложения", "права резерва", "резерв пакета", "конфликт предложения"} {
		t.Run(damage, func(t *testing.T) {
			f := newProposalJournalFixture(t, true)
			crashProposalApply(t, f, true)
			path := filepath.Join(f.journal, "proposal.bak")
			mode := fs.FileMode(0o640)
			switch damage {
			case "права резерва":
				if err := os.Chmod(path, 0o600); err != nil {
					t.Fatal(err)
				}
			case "резерв пакета":
				path, mode = filepath.Join(f.journal, "package", "description.md"), 0o600
				journalPut(t, path, []byte("повреждение"), mode)
			case "конфликт предложения":
				path = f.proposal
				journalPut(t, path, []byte("чужое предложение"), mode)
			default:
				journalPut(t, path, []byte("повреждение"), mode)
			}
			packageBefore, _ := os.ReadFile(filepath.Join(f.target, "description.md"))
			proposalBefore, _ := os.ReadFile(f.proposal)
			if err := RecoverProject(f.local, f.project); err == nil {
				t.Fatal("восстановление приняло повреждение или конфликт")
			}
			packageAfter, _ := os.ReadFile(filepath.Join(f.target, "description.md"))
			proposalAfter, _ := os.ReadFile(f.proposal)
			if !bytes.Equal(packageBefore, packageAfter) || !bytes.Equal(proposalBefore, proposalAfter) {
				t.Fatal("непроверенный резерв успел изменить одного участника")
			}
			if _, err := os.Stat(filepath.Join(f.journal, "pending.json")); err != nil {
				t.Fatal("неудачное восстановление потеряло журнал")
			}
			data := f.publication.Before
			if damage == "резерв пакета" {
				data = []byte("до")
			}
			journalPut(t, path, data, mode)
			if err := RecoverProject(f.local, f.project); err != nil {
				t.Fatal(err)
			}
			f.assertBefore(t)
		})
	}
}

// Начальный отказ не вызывает изменение пакета; конфликт, возникший во время работы,
// сохраняет чужой файл и журнал для разбора вместо затирания внешней правки.
func TestJournalProposalChecksCurrentBytes(t *testing.T) {
	for _, phase := range []string{"до начала", "проверка входов", "во время пакета"} {
		t.Run(phase, func(t *testing.T) {
			f := newProposalJournalFixture(t, true)
			if phase == "до начала" {
				journalPut(t, f.proposal, []byte("чужой файл"), 0o640)
			}
			if phase == "проверка входов" {
				f.publication.CheckBefore = func() error { return errors.New("входы изменились") }
			}
			called := false
			err := applyPackage(f.local, f.project, f.target, func() error {
				called = true
				f.changePackage(t)
				journalPut(t, f.proposal, []byte("чужой файл"), 0o640)
				return nil
			}, f.publication)
			if err == nil || called != (phase == "во время пакета") {
				t.Fatalf("проверка пропущена: called=%v, err=%v", called, err)
			}
			if phase == "во время пакета" {
				data, _ := os.ReadFile(f.proposal)
				if string(data) != "чужой файл" {
					t.Fatal("откат затёр чужое предложение")
				}
				journalPut(t, f.proposal, f.publication.Before, 0o640)
				if err := RecoverProject(f.local, f.project); err != nil {
					t.Fatal(err)
				}
				f.assertBefore(t)
			}
		})
	}
}

// Защищённая image-попытка остаётся вне резервов и не меняется при откате двух участников.
func TestJournalProposalKeepsProtectedImageAttempts(t *testing.T) {
	t.Cleanup(mediaproviders.Register("test", mediaproviders.Info{Title: "Подставной сервис", Kinds: []string{mediaproviders.Image}, Paid: true}))
	f := newProposalJournalFixture(t, true)
	request := []byte(`{"kind":"image","command":"text_to_image"}`)
	sha := digestHex(request)
	root := filepath.Join(f.target, "images", "K01")
	journalPut(t, filepath.Join(root, "request.json"), request, 0o644)
	journalPut(t, filepath.Join(root, "attempt.json"), []byte(`{"status":"downloaded","request_sha256":"`+sha+`"}`), 0o644)
	journalPut(t, filepath.Join(root, "original.png"), []byte("платный оригинал без настоящего кодека"), 0o600)
	workflow := []byte(`{"image_requests":[{"frame_id":"K01","provider":"test","request_dir":"images/K01","request_sha256":"` + sha + `"}]}`)
	journalPut(t, filepath.Join(f.target, "workflow.json"), workflow, 0o644)
	original, err := imageFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	err = applyPackage(f.local, f.project, f.target, func() error {
		journalPut(t, filepath.Join(f.target, "description.md"), []byte("после"), 0o600)
		if _, err := os.Stat(filepath.Join(f.journal, "package", "images", "K01")); !os.IsNotExist(err) {
			t.Fatalf("платный оригинал попал в резерв: %v", err)
		}
		return errors.New("сбой после записи пакета")
	}, f.publication)
	if err == nil {
		t.Fatal("нет отказа")
	}
	f.assertBefore(t)
	after, err := imageFiles(root)
	if err != nil || !dynvalue.DeepStrictEqual(original, after) {
		t.Fatalf("платная попытка изменилась: %v", err)
	}
}

// Шлюз остаётся закрытым при отказе отката и открывается после восстановления обоих участников.
func TestJournalProposalRecoveryKeepsWriteGate(t *testing.T) {
	f := newProposalJournalFixture(t, true)
	RegisterApplyWriteCheck(f.local)
	t.Cleanup(func() { projectfs.SetWriteCheck("production-apply", nil) })
	crashProposalApply(t, f, true)
	if err := projectfs.CheckWrite(f.project); err == nil {
		t.Fatal("оставшийся журнал не закрыл запись")
	}
	if err := RecoverProject(f.local, f.project); err != nil {
		t.Fatal(err)
	}
	if err := projectfs.CheckWrite(f.project); err != nil {
		t.Fatal(err)
	}
	f.assertBefore(t)
}

// Непригодная форма участника и исчезнувший текущий файл сохраняют журнал для разбора;
// отсутствие proposal не маскируется под отсутствие самого pending.json.
func TestJournalProposalRejectsInvalidRecoveryParticipant(t *testing.T) {
	for _, damage := range []string{"путь", "digest", "права", "карта пакета", "нет текущего файла"} {
		t.Run(damage, func(t *testing.T) {
			f := newProposalJournalFixture(t, true)
			crashProposalApply(t, f, true)
			pendingPath := filepath.Join(f.journal, "pending.json")
			value, err := readJSON(pendingPath)
			if err != nil {
				t.Fatal(err)
			}
			record := value.(*dynvalue.Object)
			proposal := record.Value("proposal").(*dynvalue.Object)
			switch damage {
			case "путь":
				proposal.Set("path", "plan/project.json")
			case "digest":
				proposal.Set("before", "не отпечаток")
			case "права":
				proposal.Set("mode", 512.0)
			case "карта пакета":
				record.Set("packageBackupFiles", nil)
			case "нет текущего файла":
				if err := os.Remove(f.proposal); err != nil {
					t.Fatal(err)
				}
			}
			journalPut(t, pendingPath, []byte(dynvalue.Stringify(record)), 0o600)
			if err := RecoverProject(f.local, f.project); err == nil {
				t.Fatal("повреждённый участник не остановил восстановление")
			}
			data, err := os.ReadFile(filepath.Join(f.target, "description.md"))
			if err != nil || string(data) != "после" {
				t.Fatalf("пакет изменён до проверки участника: %q, %v", data, err)
			}
			if _, err := os.Stat(pendingPath); err != nil {
				t.Fatal("журнал потерян")
			}
		})
	}
}
