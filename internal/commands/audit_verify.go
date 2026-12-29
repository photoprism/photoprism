package commands

import (
	"context"
	"fmt"
	"strconv"

	"github.com/dustin/go-humanize/english"
	"github.com/urfave/cli/v2"

	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/txt/report"
)

const (
	// auditVerifyBreak is the exit code if audit events were changed or removed.
	auditVerifyBreak = 1
	// auditVerifyFailed is the exit code if the audit events could not be checked.
	auditVerifyFailed = 2
)

// AuditVerifyCommand configures the command name, flags, and action. Editions that record activity register it.
var AuditVerifyCommand = &cli.Command{
	Name:  "verify",
	Usage: "Checks whether audit events were changed or removed",
	Description: "This command checks the signatures and the order of all audit events without changing anything. " +
		"It exits with 0 if it finds no break, with 1 if it finds one, including those that were already found and recorded before, " +
		"and with 2 if the events could not be checked, e.g. because there are none, or the database or the signing key is not available. " +
		"Restores, resets, events that could not be written, and starts of the server that follow an unclean shutdown are listed as well, " +
		"but do not change the exit code.",
	Flags:  report.CliFlags,
	Action: auditVerifyAction,
}

// auditVerifyAction checks all audit events and reports what was found.
func auditVerifyAction(ctx *cli.Context) error {
	format, err := report.CliFormatStrict(ctx)

	if err != nil {
		return err
	}

	conf, err := InitConfig(ctx)

	if err != nil {
		return cli.Exit(fmt.Errorf("audit events could not be checked (%w)", err), auditVerifyFailed)
	}

	defer conf.Shutdown()

	if !activity.Enabled() {
		return cli.Exit("audit events could not be checked, as they are not recorded without an activated license", auditVerifyFailed)
	}

	result, err := activity.Verify(context.Background())

	if err != nil {
		return cli.Exit("audit events could not be checked: "+clean.Error(err), auditVerifyFailed)
	}

	// A server records its start, so there is at least one event.
	if result.Checked == 0 && len(result.New) == 0 {
		return cli.Exit("audit events could not be checked, as there are none", auditVerifyFailed)
	}

	rows, cols := auditVerifyReport(result)
	out, err := report.Render(rows, cols, report.Options{Format: format, NoWrap: true})

	if err != nil {
		return cli.Exit(err, auditVerifyFailed)
	}

	fmt.Printf("\n%s\n", out)

	if n := len(result.New) + len(result.Recorded); n > 0 {
		return cli.Exit("found "+english.Plural(n, "break", "breaks")+" in the audit events", auditVerifyBreak)
	}

	return nil
}

// auditVerifyReport returns the result of a check as a table, with one row for each break, restore, and reset.
func auditVerifyReport(result activity.Result) (rows [][]string, cols []string) {
	cols = []string{"Result", "Count", "First ID", "Last ID", "Reason"}

	add := func(name, reason string, b activity.Break) {
		row := []string{name, "", "", "", reason}

		// The IDs are unknown if e.g. the head file is missing.
		if b.Last > 0 {
			row[1] = strconv.FormatUint(uint64(b.Last-b.First+1), 10)
			row[2], row[3] = strconv.FormatUint(uint64(b.First), 10), strconv.FormatUint(uint64(b.Last), 10)
		}

		rows = append(rows, row)
	}

	rows = append(rows, []string{"checked", strconv.FormatUint(result.Checked, 10), "", "", ""})

	for _, b := range result.New {
		add("new break", b.Reason, b)
	}

	for _, b := range result.Recorded {
		add("recorded break", b.Reason, b)
	}

	// Their reason is either a restore or a reset.
	for _, b := range result.Restores {
		add(b.Reason, "", b)
	}

	if result.Lost > 0 {
		rows = append(rows, []string{"lost", strconv.FormatUint(result.Lost, 10), "", "", ""})
	}

	if result.Unclean > 0 {
		rows = append(rows, []string{"unclean shutdown", strconv.Itoa(result.Unclean), "", "", ""})
	}

	return rows, cols
}
