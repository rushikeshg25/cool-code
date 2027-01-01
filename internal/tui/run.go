package tui

import (
	"errors"
	"github.com/rushikeshg25/cool-code/internal/mobile"
	"io"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/rushikeshg25/cool-code/internal/agent"
)

// RunOptions configure an interactive session.
type RunOptions struct {
	Mobile    string
	Headless  bool
	Processor *agent.Processor
	RootDir   string
	Version   string
	Copy      bool
	SessionID string
	// Notices are shown once at the top of the transcript at startup.
	Notices []string
}

// Run starts the interactive TUI and blocks until the user exits.
func Run(opts RunOptions) error {
	m := newModel(opts.Processor, opts.RootDir, opts.Version, opts.Copy, opts.SessionID)
	for _, notice := range opts.Notices {
		m.appendSystem(notice)
	}

	// Repopulate the transcript from a resumed session so the prior
	// conversation is visible, not just restored into the model's context.
	m.repopulateTranscript()

	br := &bridge{}
	m.bridge = br

	options := []tea.ProgramOption{tea.WithAltScreen(), tea.WithMouseCellMotion(), tea.WithOutput(keyboardOutput{os.Stdout})}
	if opts.Headless {
		options = []tea.ProgramOption{tea.WithInput(nil), tea.WithoutRenderer(), tea.WithOutput(io.Discard)}
	}
	prog := tea.NewProgram(m, options...)
	if opts.Mobile != "" {
		if len(opts.Processor.ExtraDirs()) != 0 {
			return errors.New("mobile sharing requires a single project directory")
		}
		kind := "Terminal"
		if opts.Headless {
			kind = "Service"
		}
		h, code, err := mobile.Listen(opts.RootDir, opts.Mobile, kind)
		if err != nil {
			return err
		}
		defer h.Close()
		m.phone = h
		m.syncPhone()
		mobile.PrintPairing(os.Stderr, code)
		if !opts.Headless {
			m.appendSystem("Mobile pairing · private · expires in 5 minutes\n" + code)
		}
		go func() {
			for {
				select {
				case <-h.Done():
					return
				case r := <-h.Requests():
					prog.Send(r)
				}
			}
		}()
	}
	br.prog = prog
	opts.Processor.SetConfirmHandlers(br.confirm, br.confirmEdit)
	opts.Processor.SetTestConfirmHandler(br.confirmTest)
	opts.Processor.SetQuestionHandler(br.askQuestion)

	_, err := prog.Run()
	return err
}
