package kling

import (
	"testing"

	"songframe/internal/toolrt"
)

// TestReviewPartialCompletedIsTerminal сохраняет воспроизведение частичного заказа:
// две готовые работы из трёх должны попасть в получение, а не в бесконечное ожидание.
func TestReviewPartialCompletedIsTerminal(t *testing.T) {
	request := toolrt.NewDict()
	request.Set("kind", "image")
	request.Set("outputs", toolrt.NewInt(3))
	work := func(status string) *toolrt.Dict {
		w := toolrt.NewDict()
		w.Set("status", status)
		w.Set("contentType", "image")
		w.Set("urlWithoutWatermark", "https://example.invalid/"+status)
		return w
	}
	body := toolrt.NewDict()
	body.Set("generationId", "g1")
	body.Set("status", "partial_completed")
	body.Set("works", []any{work("succeed"), work("succeed"), work("failed")})
	answer, err := pollAnswer(body, request, "g1")
	if err != nil {
		t.Fatal(err)
	}
	urls, _ := answer.Value("outputs").([]any)
	if answer.Value("status") != "completed" || len(urls) != 2 {
		t.Fatalf("конечный частичный заказ: %v", answer)
	}
}
