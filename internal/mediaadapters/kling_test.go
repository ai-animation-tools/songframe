package mediaadapters

import (
	"context"
	"errors"
	"testing"
	"time"

	"songframe/internal/mediaapi"
	"songframe/internal/providers/kling"
)

// TestKlingSubmitWithoutProfileNotSubmitted проверяет локальную ошибку до создания клиента:
// она не должна удерживать попытку как потенциально оплаченную.
func TestKlingSubmitWithoutProfileNotSubmitted(t *testing.T) {
	previous := StateDir
	StateDir = func() (string, error) { return "", errors.New("профиль недоступен") }
	t.Cleanup(func() { StateDir = previous })
	_, err := (klingAdapter{}).Submit(context.Background(), t.TempDir(), nil, nil, time.Second)
	if !mediaapi.IsNotSubmitted(err) {
		t.Fatalf("%T: %v", err, err)
	}
}

// TestKlingSubmissionFailureBoundary сохраняет различие отказа и реальной неопределённости.
func TestKlingSubmissionFailureBoundary(t *testing.T) {
	unknown := errors.New("обрыв после отправки")
	if failure(unknown) != unknown || mediaapi.IsNotSubmitted(failure(unknown)) {
		t.Fatal("неизвестный исход стал разрешением повтора")
	}
	if !mediaapi.IsNotSubmitted(failure(&kling.NotSubmittedError{Message: "не отправлено"})) {
		t.Fatal("потерян явный отказ до отправки")
	}
}
