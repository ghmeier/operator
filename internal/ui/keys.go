package ui

import tea "github.com/charmbracelet/bubbletea"

// Keys typed quickly arrive as one message, which matches no key binding.
func KeysTypedTogether(message tea.Msg) []tea.KeyMsg {
	burst, isKey := message.(tea.KeyMsg)
	if !isKey || burst.Type != tea.KeyRunes || burst.Paste || burst.Alt || len(burst.Runes) < 2 {
		return nil
	}
	keys := make([]tea.KeyMsg, len(burst.Runes))
	for index, character := range burst.Runes {
		keys[index] = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{character}}
	}
	return keys
}
