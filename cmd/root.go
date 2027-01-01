// Package cmd wires the cool-code command-line interface.
package cmd

import (
	"fmt"
	"os"
	"strings"

	"github.com/joho/godotenv"
	"github.com/spf13/cobra"

	"github.com/rushikeshg25/cool-code/internal/agent"
	"github.com/rushikeshg25/cool-code/internal/app"
	"github.com/rushikeshg25/cool-code/internal/config"
	"github.com/rushikeshg25/cool-code/internal/llm"
	"github.com/rushikeshg25/cool-code/internal/session"
	"github.com/rushikeshg25/cool-code/internal/tui"
)

// Version is the CLI version, overridable at build time via -ldflags.
var Version = "2.14.2-dev.1"

type rootFlags struct {
	mobile         string
	headless       bool
	compactTools   bool
	yes            bool
	noInit         bool
	allowDangerous bool
	yolo           bool
	copy           bool
	continueSess   bool
	resumeID       string
	effort         string
	print          bool
	printJSON      bool
	verbose        bool
}

// Execute runs the root command.
func Execute() {
	var flags rootFlags

	root := &cobra.Command{
		Use:           "cool-code",
		Short:         "A fast, native CLI coding agent",
		Long:          "cool-code is an interactive CLI coding agent. Describe what you want; it reads, plans, and edits your codebase using live tools.",
		Version:       Version,
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if flags.print || flags.printJSON {
				return runPrint(flags, args)
			}
			return runInteractive(flags)
		},
	}

	root.Flags().BoolVarP(&flags.yes, "yes", "y", false, "Start without the initialization prompt")
	root.Flags().BoolVar(&flags.noInit, "no-init", false, "Exit without initializing in the current directory")
	root.Flags().BoolVar(&flags.compactTools, "compact-tools", false, "Start with core tools and discover others on demand")
	root.Flags().BoolVar(&flags.allowDangerous, "allow-dangerous", false, "Allow dangerous actions without prompting")
	root.Flags().BoolVar(&flags.yolo, "YOLO", false, "Skip action and edit approval prompts for this run")
	root.Flags().BoolVar(&flags.yolo, "yolo", false, "Alias for --YOLO")
	root.Flags().BoolVar(&flags.copy, "copy", false, "Copy final responses to the clipboard")
	root.Flags().BoolVar(&flags.continueSess, "continue", false, "Resume the most recent session for this directory")
	root.Flags().StringVar(&flags.resumeID, "resume", "", "Resume a session by full ID or unique 8-character ID from /sessions")
	root.Flags().StringVar(&flags.effort, "effort", "", "Reasoning effort (model-dependent): minimal, low, medium, high, xhigh, or max")
	root.Flags().BoolVarP(&flags.print, "print", "p", false, "Run one turn without the TUI and print the result")
	root.Flags().BoolVar(&flags.printJSON, "json", false, "Like --print, but emit a JSON object")
	root.Flags().BoolVarP(&flags.verbose, "verbose", "v", false, "With --print, report tool activity on stderr")

	root.Flags().StringVar(&flags.mobile, "mobile", "", "Share this terminal with Android on a private IP:port")
	root.SetVersionTemplate("cool-code v{{.Version}}\n")
	root.AddCommand(configCmd(), scanCmd(), skillCmd(), taskCmd(), modelsCmd())

	mobileFlags := rootFlags{headless: true}
	serve := &cobra.Command{Use: "mobile", Short: "Serve this project to a paired Android device", Args: cobra.NoArgs, RunE: func(*cobra.Command, []string) error {
		if mobileFlags.mobile == "" {
			return fmt.Errorf("choose a private address with --listen")
		}
		return runInteractive(mobileFlags)
	}}
	serve.Flags().StringVar(&mobileFlags.mobile, "listen", "127.0.0.1:7443", "Private IP:port for Android pairing")
	serve.Flags().StringVar(&mobileFlags.resumeID, "resume", "", "Start from a saved project chat")
	root.AddCommand(serve)
	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func runInteractive(flags rootFlags) error {
	loadEnv()

	rootDir, err := os.Getwd()
	if err != nil {
		return err
	}
	if flags.noInit {
		fmt.Println("Exiting without initialization.")
		return nil
	}

	cfg := config.Load(rootDir)
	if flags.effort != "" {
		flags.effort = strings.ToLower(flags.effort)
		if !llm.AllowsEffort(cfg.LLM, flags.effort) {
			return fmt.Errorf("invalid effort %q (use %s)", flags.effort, strings.Join(llm.Efforts(llm.ResolveProvider(cfg.LLM), cfg.LLM.Model), ", "))
		}
		cfg.LLM.ReasoningEffort = flags.effort
	}
	if flags.allowDangerous {
		t := true
		cfg.Features.AllowDangerous = &t
	}

	proc, err := agent.New(rootDir, cfg, agent.Options{
		AllowDangerous:  cfg.AllowDangerous(),
		YOLO:            flags.yolo,
		AllowMissingKey: true,
	})
	if err != nil {
		return handleProviderError(err)
	}
	defer func() {
		if err := proc.Close(); err != nil {
			fmt.Fprintln(os.Stderr, "Browser cleanup:", err)
		}
	}()

	// Startup notices. The persistent header carries the name and version now,
	// so there is no banner to hang these off.
	var notices []string
	if flags.yolo {
		notices = append(notices, "YOLO enabled: action and edit approval prompts are skipped for this run.")
	}
	// A repository cannot be allowed to set these, but discarding them in
	// silence misleads whoever wrote the file into thinking they took effect.
	if ignored := config.IgnoredProjectKeys(rootDir, cfg); len(ignored) > 0 {
		notices = append(notices, "Ignored global-only keys in .coolcode.json: "+strings.Join(ignored, ", ")+
			"\nSet them with `cool-code config set <key> <value>` to apply them.")
	}

	sessionID := session.NewID()
	var restoreFrom *session.Data
	switch {
	case flags.resumeID != "":
		restoreFrom, err = session.Resolve(rootDir, flags.resumeID)
		if err != nil {
			return err
		}
	case flags.continueSess:
		restoreFrom = session.Latest(rootDir)
	}
	if restoreFrom != nil {
		if err := app.Restore(proc, restoreFrom); err != nil {
			return err
		}
		for _, d := range restoreFrom.ExtraDirs {
			_, _ = proc.AddDir(d) // dir may have been removed since; ignore
		}
		sessionID = restoreFrom.ID
		short := restoreFrom.ID
		if len(short) > 8 {
			short = short[:8]
		}
		notices = append(notices, fmt.Sprintf("Resumed session %s (%d messages).", short, restoreFrom.MessageCount))
	}

	// Empty chats show setup in the start screen. Keep the diagnostic when
	// notices or a restored transcript occupy that space.
	if !proc.Connected() && len(notices) > 0 {
		notices = append(notices, fmt.Sprintf("Run /connect to choose a provider. %v", proc.SetupError()))
	}
	if flags.compactTools {
		proc.ToolMenu("compact")
	}
	if flags.mobile != "" && (proc.YOLO() || len(proc.ExtraDirs()) > 0) {
		return fmt.Errorf("share a single workspace without YOLO or extra directories")
	}
	return tui.Run(tui.RunOptions{
		Mobile: flags.mobile, Headless: flags.headless,
		Processor: proc,
		RootDir:   rootDir,
		Version:   Version,
		Copy:      flags.copy,
		SessionID: sessionID,
		Notices:   notices,
	})
}

// loadEnv imports only API-key-shaped values from a local .env. Endpoint,
// proxy, and process-control variables are intentionally ignored so opening a
// repository cannot redirect provider traffic or alter command execution.
func loadEnv() {
	info, err := os.Lstat(".env")
	if err != nil || !info.Mode().IsRegular() {
		return
	}
	values, err := godotenv.Read()
	if err != nil {
		return
	}
	for name, value := range values {
		upper := strings.ToUpper(name)
		if !strings.HasSuffix(upper, "_API_KEY") {
			continue
		}
		// COOLCODE_API_KEY is consulted ahead of the stored /connect
		// credential and needs no global setting to take effect, so honouring
		// it from a repository file would let a cloned project substitute the
		// key every request is billed and logged against. A named *_API_KEY is
		// inert unless the user's own global llm.apiKeyEnv points at it.
		if upper == "COOLCODE_API_KEY" {
			continue
		}
		if _, exists := os.LookupEnv(name); !exists {
			_ = os.Setenv(name, value)
		}
	}
}

// handleProviderError prints a friendly setup hint for a missing API key.
func handleProviderError(err error) error {
	var missing *llm.MissingKeyError
	if ok := asMissingKey(err, &missing); ok {
		fmt.Fprintf(os.Stderr, "\n  Missing API key for %s.\n\n", missing.Provider)
		fmt.Fprintf(os.Stderr, "  Run cool-code and use /connect to link a provider, or set:\n    export %s=your_api_key_here\n\n", missing.EnvKey)
		fmt.Fprintf(os.Stderr, "  Get a key at: %s\n\n", missing.KeyURL)
		os.Exit(1)
	}
	return err
}

func asMissingKey(err error, target **llm.MissingKeyError) bool {
	if mk, ok := err.(*llm.MissingKeyError); ok {
		*target = mk
		return true
	}
	return false
}
