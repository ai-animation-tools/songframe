package resources

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

// TestFonts закрепляет SHA-256 встроенных шрифтов и лицензии: от метрик шрифтов зависят ширины
// строк карточек аниматика.
func TestFonts(t *testing.T) {
	want := map[string]string{
		FontDejaVuSans:     "ae7b7855e115a5966d8b1b3f80f254ccc117ec86f9965e202ee2940453837280",
		FontDejaVuSansBold: "5c1247acef7f2b8522a31742c76d6adcb5569bacc0be7ceaa4dc39dd252ce895",
		"LICENSE":          "42c838f0d8f487146df24ffbdd155409c031c40769df8a557ae61623496938f5",
	}
	for name, digest := range want {
		data, err := Font(name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		sum := sha256.Sum256(data)
		if got := hex.EncodeToString(sum[:]); got != digest {
			t.Errorf("%s: SHA-256 %s, ожидался %s", name, got, digest)
		}
	}
	if _, err := Font("missing.ttf"); err == nil {
		t.Error("неизвестный шрифт должен давать ошибку")
	}
}

// TestSkills закрепляет SHA-256 встроенного промпта сценарного прохода: от него зависит промпт
// задания, поэтому любая правка должна быть осознанной.
func TestSkills(t *testing.T) {
	text, err := Skill(SkillScenario)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(text))
	if got := hex.EncodeToString(sum[:]); got != "0670c025b9a55bb9f2f33ad3b4a066cd95131bf4521c18b59f9eb7db2fac73a0" {
		t.Errorf("ai-clip-scenario/SKILL.md: SHA-256 %s", got)
	}
	if _, err := Skill("missing"); err == nil {
		t.Error("неизвестный скилл должен давать ошибку")
	}
}

// TestProviderDocs закрепляет SHA-256 встроенных документов провайдеров: их раздел «Указания
// агенту» входит в промпт задания, поэтому любая правка документа должна быть осознанной. Байты
// самого раздела дополнительно сверяют эталоны промптов (internal/providers, TestGuidesGolden).
func TestProviderDocs(t *testing.T) {
	want := map[[2]string]string{
		{"image", "kling"}:  "be825a37b9f888ea2d444127b8b7aa54757f0f4e0f439a24eac2f9e1ccb23465",
		{"image", "codex"}:  "137ab92cc4b6e3cc9bf1192fa724c1ad571d620167f3858b6c6ee7aaa7b7eed2",
		{"video", "kling"}:  "568ee709a5b125ed42f0ff023033e3196f118d921e29a2d7acb6b2bb80099b5d",
		{"video", "manual"}: "6368a119640865dd1b9c09062bd5efd7f5fe7434650cf5d916e023fe6b05ab1f",
	}
	for key, digest := range want {
		data, err := ProviderDoc(key[0], key[1])
		if err != nil {
			t.Fatalf("%s/%s: %v", key[0], key[1], err)
		}
		sum := sha256.Sum256(data)
		if got := hex.EncodeToString(sum[:]); got != digest {
			t.Errorf("%s/%s.md: SHA-256 %s, ожидался %s", key[0], key[1], got, digest)
		}
	}
	if _, err := ProviderDoc("video", "codex"); err == nil {
		t.Error("отсутствующий документ должен давать ошибку")
	}
}
