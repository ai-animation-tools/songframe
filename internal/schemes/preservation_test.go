package schemes

import (
	"errors"
	"os"
	"testing"

	"songframe/internal/golden"
)

// TestTrailingDocumentPreservation проверяет EOF и запрет записи поверх повреждённого
// документа: ни чтение, ни отказ сохранения не меняют байты и имена файлов проекта.
func TestTrailingDocumentPreservation(t *testing.T) {
	for _, tail := range []string{`{}`, `[]`, `null`, `false`, `17`, `"текст"`, `мусор`, `}`, "\x00", "\xef\xbb\xbf"} {
		t.Run(tail, func(t *testing.T) {
			project := newProject(t)
			raw := []byte(`{"schema_version":1,"schemes":[]}` + "\n" + tail)
			if err := os.WriteFile(Path(project), raw, 0600); err != nil {
				t.Fatal(err)
			}
			before, err := golden.TreeDigest(project)
			if err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if _, _, err := Read(project); !errors.Is(err, errDamaged) {
					t.Fatalf("чтение не отвергло хвост: %v", err)
				}
				if _, err := Save(project, sample()); !errors.Is(err, errDamaged) {
					t.Fatalf("сохранение не отвергло хвост: %v", err)
				}
				after, err := golden.TreeDigest(project)
				if err != nil {
					t.Fatal(err)
				}
				if before != after {
					t.Fatal("повреждённое дерево изменилось")
				}
			}
		})
	}
}

// TestDocumentWhitespace допускает штатный документ и пробелы до EOF, не меняя файл чтением.
func TestDocumentWhitespace(t *testing.T) {
	for _, tail := range []string{"", " \t\r\n"} {
		t.Run(tail, func(t *testing.T) {
			project := newProject(t)
			raw := []byte(`{"schema_version":1,"schemes":[]}` + tail)
			if err := os.WriteFile(Path(project), raw, 0600); err != nil {
				t.Fatal(err)
			}
			before, err := golden.TreeDigest(project)
			if err != nil {
				t.Fatal(err)
			}
			document, missing, err := Read(project)
			if err != nil || missing {
				t.Fatalf("%v, missing=%v", err, missing)
			}
			after, err := golden.TreeDigest(project)
			if err != nil || before != after {
				t.Fatalf("чтение изменило дерево: %v", err)
			}
			if _, err := Save(project, document); err != nil {
				t.Fatal(err)
			}
		})
	}
}
