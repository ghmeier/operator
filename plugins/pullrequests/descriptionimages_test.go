package pullrequests

import (
	"bytes"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/ghmeier/operator/internal/ui"
)

const attachmentAddress = "https://github.com/user-attachments/assets/0b0d1f3c-5d1e-4a53-8c47-3f0a6c1d9e11"

func smallPNG(t *testing.T) []byte {
	t.Helper()
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 80, 40))); err != nil {
		t.Fatal(err)
	}
	return encoded.Bytes()
}

func TestDescriptionDrawsAnImageInTheDescriptionAndInAComment(t *testing.T) {
	provider := newFakeProvider()
	provider.description = "Before\n\n<img width=\"80\" alt=\"screenshot\" src=\"" + attachmentAddress + "\">\n"
	provider.conversation = []ConversationEntry{{Author: "reviewer", Body: "![again](" + attachmentAddress + ")"}}
	provider.pictures = map[string][]byte{attachmentAddress: smallPNG(t)}
	var terminal strings.Builder

	model := newSetup(provider).drawingImagesTo(&terminal).started(t)
	press(t, model, "p")

	shown := model.View()
	if strings.Count(shown, string(ui.ImagePlaceholder)) == 0 || strings.Contains(shown, "screenshot") || strings.Contains(shown, "again") {
		t.Fatalf("the images were not drawn in place of their text:\n%s", view(model))
	}
	if !strings.Contains(terminal.String(), "a=t,") {
		t.Fatalf("nothing was transmitted to the terminal: %q", terminal.String())
	}
	if provider.pictureFetches[attachmentAddress] != 1 {
		t.Fatalf("fetches = %d, expected the shared address to be fetched once", provider.pictureFetches[attachmentAddress])
	}
}

func TestDescriptionShowsTheAltTextAndAddressWhenDrawingIsOff(t *testing.T) {
	provider := newFakeProvider()
	provider.description = "<img alt=\"screenshot\" src=\"" + attachmentAddress + "\">"

	model := newSetup(provider).started(t)
	press(t, model, "p")

	shown := view(model)
	if !strings.Contains(shown, "screenshot") || !strings.Contains(shown, attachmentAddress) {
		t.Fatalf("view:\n%s", shown)
	}
}
