package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"gitlab.com/codevita-solutions/glabby/internal/app"
	"gitlab.com/codevita-solutions/glabby/internal/config"
	"gitlab.com/codevita-solutions/glabby/internal/telemetry"
	"gitlab.com/codevita-solutions/glabby/internal/ui"
	"gitlab.com/codevita-solutions/glabby/internal/ui/theme"
)

const (
	dateLayout    = "2006-01-02"
	setOffMessage = "telemetry off. Nothing more will be sent; pending counts were deleted."
	noIDText      = "<created when the first counts are sent>"
	offNotCleaned = "telemetry is off, but the pending counts could not be deleted"
)

// env is the machine the telemetry commands run on.
func (o *options) env() telemetryEnv {
	if o.telEnv != nil {
		return *o.telEnv
	}
	getenv := o.getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	return telemetryEnv{getenv: getenv, stateDir: debugStateDir, now: time.Now, endpoint: telemetry.Endpoint}
}

// store is the counts file of the state directory dir.
func (e telemetryEnv) store(dir string) *telemetry.FileStore {
	st := telemetry.NewFileStore(filepath.Join(dir, storeFile))
	if e.lockWait > 0 {
		st.SetWait(e.lockWait)
	}
	return st
}

func newTelemetryCmd(o *options) *cobra.Command {
	c := &cobra.Command{Use: "telemetry", Short: "See or reset the anonymous usage counts"}
	c.AddCommand(telemetryShowCmd(o), telemetryResetCmd(o), telemetrySwitchCmd(o, true), telemetrySwitchCmd(o, false))
	return c
}

// saveTelemetryChoice writes the choice and its date to the config atomically.
func saveTelemetryChoice(path string, on bool, now time.Time) error {
	return config.Update(path, func(cfg *config.Config) error {
		cfg.Telemetry, cfg.TelemetryChosen = "off", now.Format(dateLayout)
		if on {
			cfg.Telemetry = "on"
		}
		return nil
	})
}

// consentSaver is the shell's save hook for the first-start answer: stale counts
// are dropped on a yes, then the config, then the counter. It runs in a
// tea.Cmd, never in Update. Its errors are fixed texts for the toast; a "no"
// whose clean-up failed still saved the choice and says so.
func consentSaver(cfgPath string, c *telemetry.Counter, env telemetryEnv) func(bool) error {
	notSaved := ui.ConsentError("could not save the telemetry choice")
	return func(on bool) error {
		// The notice may be stale: another pane or `glabby telemetry off` may
		// have answered since it opened. An answer in the config is never
		// overwritten from here.
		stored, err := saveFirstChoice(cfgPath, on, env)
		if err != nil {
			return notSaved
		}
		if stored != "" {
			return keepStored(c, telemetry.StateOf(config.Config{Telemetry: stored}) == telemetry.StateOn)
		}
		if err := c.SetEnabled(on); err != nil {
			return ui.ConsentError(offNotCleaned)
		}
		return nil
	}
}

// saveFirstChoice writes the answer only if the config is still unanswered.
// It returns the answer found there otherwise, and writes nothing.
func saveFirstChoice(cfgPath string, on bool, env telemetryEnv) (stored string, err error) {
	cur, err := config.LoadLenient(cfgPath)
	if err != nil {
		return "", err
	}
	if cur.Telemetry != "" {
		return cur.Telemetry, nil
	}
	if on { // counts left from before are not part of this consent
		if err := bumpIn(env); err != nil {
			return "", err
		}
	}
	err = config.Update(cfgPath, func(cfg *config.Config) error {
		if cfg.Telemetry != "" { // answered between the check and the write
			stored = cfg.Telemetry
			return nil
		}
		cfg.Telemetry, cfg.TelemetryChosen = "off", env.now().Format(dateLayout)
		if on {
			cfg.Telemetry = "on"
		}
		return nil
	})
	return stored, err
}

// keepStored follows the answer already in the config: the counter is on only
// if that answer is on, and the toast says nothing was changed.
func keepStored(c *telemetry.Counter, on bool) error {
	word := "off"
	if on {
		word = "on"
	}
	if err := c.SetEnabled(on); err != nil {
		return ui.ConsentError(offNotCleaned)
	}
	return ui.ConsentError("telemetry was already set to " + word)
}

// consentOptions is the shell option that shows the first-start notice, or none
// when it is not due: not a terminal, DO_NOT_TRACK or --no-telemetry set,
// nothing wired, or the notice already answered.
func consentOptions(run *telemetryRun, cfgPath string, noFlag, tty bool, env telemetryEnv) []ui.ShellOption {
	if run == nil || !tty || noFlag || telemetry.DoNotTrack(env.getenv) {
		return nil
	}
	cfg, err := config.LoadLenient(cfgPath)
	if err != nil || telemetry.StateOf(*cfg) != telemetry.StateUnset {
		return nil
	}
	return []ui.ShellOption{ui.WithConsent(consentSaver(cfgPath, run.Counter, env))}
}

func telemetryShowCmd(o *options) *cobra.Command {
	var noFlag bool
	c := &cobra.Command{
		Use:   "show",
		Short: "Print the telemetry state and exactly what would be sent",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, _, err := loadConfig(o)
			if err != nil {
				return err
			}
			return writeTelemetryShow(cmd.OutOrStdout(), *cfg, noFlag, o.env())
		},
	}
	c.Flags().BoolVar(&noFlag, "no-telemetry", false, "show the state as if --no-telemetry were given to "+app.Name)
	return c
}

func notSet(set bool) string {
	if set {
		return "set"
	}
	return "not set"
}

// telemetryHeadline is the first line: the state and why.
func telemetryHeadline(cfg config.Config, noFlag bool, env telemetryEnv) string {
	dnt := telemetry.DoNotTrack(env.getenv)
	word := "off"
	chosen := "chosen " + chosenDate(cfg.TelemetryChosen)
	switch telemetry.StateOf(cfg) {
	case telemetry.StateUnset:
		word, chosen = "unset", "not shown yet"
	case telemetry.StateOn:
		if !dnt && !noFlag {
			word = "on"
		}
	}
	return fmt.Sprintf("telemetry  %s   (%s · DO_NOT_TRACK %s · --no-telemetry %s)", word, chosen, notSet(dnt), notSet(noFlag))
}

// chosenDate is the date to print: only a real YYYY-MM-DD, never raw config
// text (it could carry terminal control sequences).
func chosenDate(s string) string {
	if _, err := time.Parse(dateLayout, s); err != nil {
		return "(date unknown)"
	}
	return s
}

func writeTelemetryShow(w io.Writer, cfg config.Config, noFlag bool, env telemetryEnv) error {
	enabled := telemetry.Enabled(cfg, env.getenv, noFlag)
	p := func(format string, a ...any) { _, _ = fmt.Fprintf(w, format, a...) }
	p("%s\n", telemetryHeadline(cfg, noFlag, env))
	if env.endpoint == "" {
		p("endpoint   <not configured; nothing is sent>\n")
	} else {
		p("endpoint   %s\n", env.endpoint)
		p("           %s\n", theme.Dim.Render("the payload has no IP address; the server sees the connection's address"))
	}
	p("privacy    %s\n", app.PrivacyURL())
	now := env.now()
	dir, derr := env.stateDir()
	var pending []telemetry.Payload
	if derr == nil && enabled {
		pending = pendingPayloads(cfg, dir, env)
	}
	switch {
	case !enabled:
		p("next send  never (telemetry is off)\n")
	case env.endpoint == "":
		p("next send  never (no endpoint is configured)\n")
	case hasCompleted(pending, now):
		p("next send  the next start (once a day, the first time the app starts)\n")
	default:
		p("next send  %s (once a day, the first time the app starts)\n", now.AddDate(0, 0, 1).Format(dateLayout))
	}
	will, todayLabel := "will", "so far; sent after today:"
	if env.endpoint == "" {
		will, todayLabel = "would", "so far:"
	}
	p("\npayload that %s be sent:\n", will)
	if len(pending) == 0 {
		if enabled {
			p("nothing yet\n")
		} else {
			p("nothing: telemetry is off\n")
		}
		return nil
	}
	today := now.Format(dateLayout)
	for _, pl := range pending {
		if pl.Day == today { // counted so far; it goes out once the day is over
			p("%s\n", todayLabel)
		}
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false) // the note for a missing id has < and >
		if err := enc.Encode(pl); err != nil {
			return errors.New("could not print the payload")
		}
		p("%s", buf.String())
	}
	return nil
}

func hasCompleted(ps []telemetry.Payload, now time.Time) bool {
	today := now.Format(dateLayout)
	for _, pl := range ps {
		if pl.Day < today {
			return true
		}
	}
	return false
}

// pendingPayloads reads the counts without creating anything; the install id
// is the stored one, or a note while none exists yet.
func pendingPayloads(cfg config.Config, dir string, env telemetryEnv) []telemetry.Payload {
	c := telemetry.New(env.store(dir), func() bool { return false }, env.now)
	id, ok := telemetry.ReadInstallID(dir)
	if !ok {
		id = noIDText
	}
	name := theme.Default
	if t, found := theme.Lookup(cfg.Theme); found {
		name = t.Name
	}
	c.SetMeta(telemetry.Meta{InstallID: id, Version: strings.TrimPrefix(app.Version, "v"), OS: runtime.GOOS, Arch: runtime.GOARCH, Theme: name})
	c.SetScreens(ui.ScreenNames())
	return c.Pending()
}

func telemetryResetCmd(o *options) *cobra.Command {
	return &cobra.Command{
		Use:   "reset",
		Short: "Give this install a new random id and delete the pending counts",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := o.env().stateDir()
			if err != nil {
				return errors.New("no state directory")
			}
			// Counts and id go together under the store lock, counts first
			// (telemetry.Reset); a running instance's earlier counts die with
			// the generation, whether or not an id existed yet.
			had, err := telemetry.Reset(o.env().store(dir), dir)
			switch {
			case errors.Is(err, telemetry.ErrIDNotReplaced):
				return errors.New("the pending counts were deleted, but the install id could not be replaced")
			case err != nil:
				return errors.New("could not reset the install id and delete the pending counts")
			}
			if !had {
				_, err = fmt.Fprintln(cmd.OutOrStdout(), "no install id exists yet, so there is nothing to reset; pending counts were deleted.")
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), "telemetry reset. This install has a new random id; pending counts were deleted.")
			return err
		},
	}
}

// bumpIn starts a new generation in the state directory of env, creating a
// counts-free state when there is none: used when telemetry turns on, so an
// instance that counted while it was off cannot land those counts afterwards.
func bumpIn(env telemetryEnv) error {
	dir, err := env.stateDir()
	if err != nil {
		return errors.New("no state directory; stale counts were not deleted")
	}
	if err := env.store(dir).Bump(nil); err != nil {
		return errors.New("could not delete the pending counts")
	}
	return nil
}

// clearPending deletes the pending counts and starts a new generation, which
// kills the counts other running instances hold. On a machine that never
// counted it creates nothing.
func clearPending(env telemetryEnv, dir string) error {
	if err := env.store(dir).Clear(); err != nil {
		return errors.New("could not delete the pending counts")
	}
	return nil
}

func setTelemetryCmd(o *options) *cobra.Command {
	return &cobra.Command{
		Use:       "set-telemetry on|off",
		Short:     "Turn anonymous usage counts on or off (off deletes the pending counts)",
		Args:      cobra.ExactArgs(1),
		ValidArgs: []string{"on", "off"},
		RunE: func(cmd *cobra.Command, args []string) error {
			if args[0] != "on" && args[0] != "off" {
				return errors.New(`set-telemetry takes "on" or "off"`)
			}
			return runSetTelemetry(o, cmd, args[0] == "on")
		},
	}
}

// telemetrySwitchCmd is `telemetry on` / `telemetry off`, the short form of
// `config set-telemetry`: the same code, so the same lock and generation path.
func telemetrySwitchCmd(o *options, on bool) *cobra.Command {
	use, short := "off", "Turn anonymous usage counts off (deletes the pending counts)"
	if on {
		use, short = "on", "Turn anonymous usage counts on"
	}
	return &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runSetTelemetry(o, cmd, on)
		},
	}
}

// runSetTelemetry saves the choice, deletes stale or pending counts and prints
// the outcome; shared by `config set-telemetry` and `telemetry on|off`.
func runSetTelemetry(o *options, cmd *cobra.Command, on bool) error {
	path, err := o.cfgPath()
	if err != nil {
		return err
	}
	env := o.env()
	if on && env.endpoint != "" { // no receiver: nothing is counted, so nothing to drop
		if err := dropStaleCounts(path, env); err != nil {
			return err
		}
	}
	if err := saveTelemetryChoice(path, on, env.now()); err != nil {
		return err
	}
	msg, err := finishSetTelemetry(on, env)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), msg)
	return err
}

// dropStaleCounts deletes counts kept from earlier when telemetry is being
// turned on from off or unset (a DO_NOT_TRACK period, a hand edit): they are
// not part of this consent.
func dropStaleCounts(path string, env telemetryEnv) error {
	prev, err := config.LoadLenient(path)
	if err != nil {
		return err
	}
	if telemetry.StateOf(*prev) == telemetry.StateOn {
		return nil
	}
	return bumpIn(env)
}

// finishSetTelemetry finishes set-telemetry: off deletes the pending counts.
func finishSetTelemetry(on bool, env telemetryEnv) (string, error) {
	if !on {
		dir, err := env.stateDir()
		if err != nil {
			return "", errors.New(offNotCleaned)
		}
		if err := clearPending(env, dir); err != nil {
			return "", errors.New(offNotCleaned)
		}
		return setOffMessage, nil
	}
	msg := "telemetry on. Anonymous counts are sent once a day; see exactly what with: " + app.Name + " telemetry show"
	if env.endpoint == "" {
		msg = "telemetry on. This build has no receiver and counts nothing; the choice applies to release builds."
	}
	if telemetry.DoNotTrack(env.getenv) {
		msg += "\nDO_NOT_TRACK is set, so nothing is sent while it is."
	}
	return msg, nil
}
