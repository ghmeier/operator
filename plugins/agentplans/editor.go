package agentplans

import (
	"github.com/ghmeier/operator/internal/plugin"
	"github.com/ghmeier/operator/internal/shell"
)

func (settings settings) openInEditor(row Row) plugin.Effect {
	command := append(append([]string{}, settings.editor.Command...), row.Path)
	return plugin.Effect{
		Notice: "Opening " + row.Doc.File + " in " + settings.editor.Name + "…",
		Command: func() error {
			_, err := shell.RunUntilExit(command...)
			if documentCheckout, found := settings.checkoutNamed(row.Repository); found {
				documentCheckout.recent.Forget()
			}
			return err
		},
	}
}
