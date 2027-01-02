package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/dustin/go-humanize/english"
	"github.com/urfave/cli/v2"

	"github.com/photoprism/photoprism/internal/auth/audit"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/txt"
	"github.com/photoprism/photoprism/pkg/txt/report"
)

// AuditEventsCommand configures the command name, flags, and action. Editions that record activity register it.
var AuditEventsCommand = &cli.Command{
	Name:  "events",
	Usage: "Displays audit events with recorded user and account activity",
	Description: "This command shows the latest audit events that match all filters, and whether their signature is valid, without changing anything. " +
		"To find out whether events are missing, run the verify command.",
	Flags:  append(append([]cli.Flag{}, report.CliFlags...), auditEventsFlags...),
	Action: auditEventsAction,
}

// auditEventsFlags are the filters for audit events, named like the parameters of the API.
var auditEventsFlags = []cli.Flag{
	&cli.IntFlag{Name: "count", Aliases: []string{"n"}, Usage: fmt.Sprintf("maximum `NUMBER` of results (up to %d)", form.MaxAuditEventsCount), Value: form.AuditEventsCount},
	&cli.UintFlag{Name: "before", Usage: "only events before the one with this `ID`"},
	&cli.StringFlag{Name: "user", Usage: "`UID` or username of the account that acted"},
	&cli.StringFlag{Name: "client", Usage: "client `UID`, or name of a client or app password"},
	&cli.StringFlag{Name: "source", Usage: "kind of access as `NAME` (" + txt.JoinOr(activity.Sources) + ")"},
	&cli.StringSliceFlag{Name: "channel", Usage: "one or more `NAMES`, separated by commas (" + txt.JoinOr(auditChannelNames()) + "), each optionally with an action, e.g. webdav/upload"},
	&cli.StringFlag{Name: "action", Usage: "`NAME` of the action, e.g. original"},
	&cli.StringFlag{Name: "outcome", Usage: "outcome as `NAME` (" + txt.JoinOr(activity.Outcomes) + ")"},
	&cli.StringFlag{Name: "ip", Usage: "client IP `ADDRESS`"},
	&cli.StringFlag{Name: "uid", Usage: "`UID` of an affected item, a picture includes its files"},
	&cli.StringFlag{Name: "path", Usage: "`TEXT` that the path or a file name contains"},
	&cli.StringFlag{Name: "after", Usage: "start `TIME` in UTC, e.g. 2026-12-29 or 2026-12-29T10:15:00Z"},
	&cli.StringFlag{Name: "until", Usage: "end `TIME` in UTC, not included"},
	&cli.BoolFlag{Name: "changes", Usage: "show the affected items with their old and new values, requires --json, --csv, or --tsv"},
}

// auditChannelNames returns the names of all channels.
func auditChannelNames() []string {
	names := make([]string, len(activity.Channels))

	for i, channel := range activity.Channels {
		names[i] = string(channel)
	}

	return names
}

// auditEventsForm returns the filters that are set with flags.
func auditEventsForm(ctx *cli.Context) (f form.SearchAuditEvents, err error) {
	if ctx.Args().Present() {
		return f, errors.New("filters must be specified with flags, see --help")
	}

	f = form.SearchAuditEvents{
		Count:   ctx.Int("count"),
		Before:  ctx.Uint("before"),
		User:    ctx.String("user"),
		Client:  ctx.String("client"),
		Source:  ctx.String("source"),
		Channel: strings.Join(ctx.StringSlice("channel"), ","),
		Action:  ctx.String("action"),
		Outcome: ctx.String("outcome"),
		IP:      ctx.String("ip"),
		UID:     ctx.String("uid"),
		Path:    ctx.String("path"),
		After:   ctx.String("after"),
		Until:   ctx.String("until"),
	}

	return f, f.Validate()
}

// auditEventsAction shows the audit events that match the filters.
func auditEventsAction(ctx *cli.Context) error {
	format, err := report.CliFormatStrict(ctx)

	if err != nil {
		return err
	}

	f, err := auditEventsForm(ctx)

	if err != nil {
		return cli.Exit(err, 2)
	}

	changes := ctx.Bool("changes")

	// A table pads all rows to the length of the longest, which can be many megabytes.
	if changes && (format == report.Default || format == report.Markdown) {
		return cli.Exit("--changes requires --json, --csv, or --tsv", 2)
	}

	return CallWithDependencies(ctx, func(conf *config.Config) error {
		events, findErr := query.AuditEvents(f)

		if findErr != nil {
			return findErr
		}

		rows, cols, reportErr := auditEventsReport(events, changes)

		if reportErr != nil {
			return reportErr
		}

		log.Infof("found %s", english.Plural(len(rows), "audit event", "audit events"))

		out, renderErr := report.Render(rows, cols, report.Options{Format: format, NoWrap: true})

		if renderErr != nil {
			return renderErr
		}

		fmt.Printf("\n%s\n", out)

		return nil
	})
}

// auditEventsReport returns the audit events as a table with the outcome of the check of their signatures, and with the
// affected items and their changes if requested.
func auditEventsReport(events entity.AuditEvents, changes bool) (rows [][]string, cols []string, err error) {
	cols = []string{"ID", "Time", "Account", "Role", "App", "Source", "Client IP", "Channel", "Action", "Outcome", "Path", "Message", "Details", "Targets", "Signature"}

	if changes {
		cols = append(cols, "Changes")
	}

	found := make(map[uint][]string, len(events))

	if err = audit.CheckEntries(entity.UnscopedDb(), events, func(e entity.AuditEvent, targets []entity.AuditEventTarget, s audit.Signature) {
		found[e.ID] = []string{
			strconv.FormatUint(uint64(e.ID), 10), e.EventTime.UTC().Format(time.RFC3339), e.UserName, e.UserRole, e.ClientName, e.Source, e.ClientIP,
			e.Channel, e.Action, e.Outcome, e.Path, e.Message, string(e.Data), strconv.Itoa(len(targets)), string(s),
		}

		if changes {
			found[e.ID] = append(found[e.ID], auditEventChanges(targets))
		}
	}); err != nil {
		return nil, cols, err
	}

	rows = make([][]string, 0, len(found))

	// Entries that were removed with their targets meanwhile can be missing, see audit.CheckEntries.
	for i := range events {
		if row := found[events[i].ID]; row != nil {
			rows = append(rows, row)
		}
	}

	return rows, cols, nil
}

// auditEventChanges returns a JSON object with the changes by UID of the affected item, or an empty string if there is none.
func auditEventChanges(targets []entity.AuditEventTarget) string {
	if len(targets) == 0 {
		return ""
	}

	values := make(map[string]json.RawMessage, len(targets))

	for _, target := range targets {
		if len(target.Changes) == 0 {
			target.Changes = nil
		}

		values[target.TargetUID] = target.Changes
	}

	result, err := report.MarshalJSON(values)

	if err != nil {
		return clean.Error(err)
	}

	return string(result)
}
