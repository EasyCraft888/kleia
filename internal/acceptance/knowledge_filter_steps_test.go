package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
)

// Filtered search steps of the knowledge index (E23-2, ADR 0064): typed
// sources, chunk metadata and the filter of a search. They belong to the
// index contract, so they run on the SQLite and on the Qdrant index.

// Filters a scenario describes after "N results at most, ".
var (
	filterKinds   = regexp.MustCompile(`^in the kinds "([^"]+)"$`)
	filterRefs    = regexp.MustCompile(`(file|note|email) "([^"]+)"`)
	filterAccount = regexp.MustCompile(`^in the emails of the account "([^"]+)"$`)
	filterSender  = regexp.MustCompile(`^in the emails not from "([^"]+)"$`)
	filterFolder  = regexp.MustCompile(`^in the emails (not )?in the folder "([^"]+)"$`)
	filterDomain  = regexp.MustCompile(`^in the emails (not )?from the domain "([^"]+)"$`)
	filterDates   = regexp.MustCompile(`^in every kind, from "([^"]+)" to "([^"]+)"$`)
	filterSince   = regexp.MustCompile(`^in the emails since "([^"]+)" and the notes$`)
)

// parseFilter reads the filter a scenario describes.
func parseFilter(desc string) (*ports.KnowledgeFilter, error) {
	if desc == "with a filter of no clause" {
		return &ports.KnowledgeFilter{}, nil
	}
	if m := filterKinds.FindStringSubmatch(desc); m != nil {
		f := &ports.KnowledgeFilter{}
		for _, k := range strings.Split(m[1], ",") {
			f.Clauses = append(f.Clauses, ports.KnowledgeClause{Kind: strings.TrimSpace(k)})
		}
		return f, nil
	}
	if m := filterAccount.FindStringSubmatch(desc); m != nil {
		return &ports.KnowledgeFilter{Clauses: []ports.KnowledgeClause{{
			Kind: ports.KnowledgeEmail, Meta: []ports.KnowledgeMatch{{Field: ports.KnowledgeFieldAccount, Values: []string{m[1]}}},
		}}}, nil
	}
	if m := filterSender.FindStringSubmatch(desc); m != nil {
		return &ports.KnowledgeFilter{Clauses: []ports.KnowledgeClause{{
			Kind: ports.KnowledgeEmail, Meta: []ports.KnowledgeMatch{{Field: ports.KnowledgeFieldSender, Values: []string{m[1]}, Not: true}},
		}}}, nil
	}
	if m := filterFolder.FindStringSubmatch(desc); m != nil {
		return &ports.KnowledgeFilter{Clauses: []ports.KnowledgeClause{{
			Kind: ports.KnowledgeEmail, Meta: []ports.KnowledgeMatch{{Field: ports.KnowledgeFieldFolder, Values: []string{m[2]}, Not: m[1] != ""}},
		}}}, nil
	}
	if m := filterDomain.FindStringSubmatch(desc); m != nil {
		return &ports.KnowledgeFilter{Clauses: []ports.KnowledgeClause{{
			Kind: ports.KnowledgeEmail, Meta: []ports.KnowledgeMatch{{Field: ports.KnowledgeFieldSenderDomain, Values: []string{m[2]}, Not: m[1] != ""}},
		}}}, nil
	}
	if m := filterSince.FindStringSubmatch(desc); m != nil {
		since, err := day(m[1])
		if err != nil {
			return nil, err
		}
		return &ports.KnowledgeFilter{Clauses: []ports.KnowledgeClause{
			{Kind: ports.KnowledgeEmail, Since: since}, {Kind: ports.KnowledgeNote},
		}}, nil
	}
	if m := filterDates.FindStringSubmatch(desc); m != nil {
		from, err := day(m[1])
		if err != nil {
			return nil, err
		}
		to, err := day(m[2])
		if err != nil {
			return nil, err
		}
		f := &ports.KnowledgeFilter{From: from, To: to}
		for _, k := range ports.KnowledgeKinds() {
			f.Clauses = append(f.Clauses, ports.KnowledgeClause{Kind: k})
		}
		return f, nil
	}
	if strings.HasPrefix(desc, "in the ") {
		f := &ports.KnowledgeFilter{}
		for _, m := range filterRefs.FindAllStringSubmatch(desc, -1) {
			f.Clauses = append(f.Clauses, ports.KnowledgeClause{Kind: m[1], Refs: []string{m[2]}})
		}
		if len(f.Clauses) > 0 {
			return f, nil
		}
	}
	return nil, fmt.Errorf("unknown filter %q", desc)
}

// names are the comma-separated names of a step, none for "".
func names(s string) []string {
	var out []string
	for _, n := range strings.Split(s, ",") {
		if n = strings.TrimSpace(n); n != "" {
			out = append(out, n)
		}
	}
	return out
}

func day(s string) (time.Time, error) {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("date %q: %w", s, err)
	}
	return t, nil
}

func initFilteredIndex(sc *godog.ScenarioContext, world func() (*knowledgeIndexWorld, error)) {
	step(sc, `^the email "([^"]+)" is indexed with the account "([^"]*)", the folders? "([^"]*)", the sender "([^"]*)" and the date "([^"]*)":$`,
		func(ctx context.Context, id, account, folders, sender, date string, table *godog.Table) error {
			w, err := world()
			if err != nil {
				return err
			}
			at, err := day(date)
			if err != nil {
				return err
			}
			// As the email feed gives them: the sender's domain beside it.
			_, domain, _ := strings.Cut(sender, "@")
			meta := ports.KnowledgeMeta{Account: account, Folders: names(folders), Sender: sender, SenderDomain: domain, Date: at}
			var chunks []ports.KnowledgeChunk
			for _, row := range table.Rows {
				t := row.Cells[0].Value
				chunks = append(chunks, ports.KnowledgeChunk{Text: t, Vector: embeddertest.Vector(t, w.model.Dimensions), Meta: meta})
			}
			w.begin()
			return w.index.Upsert(ctx, ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: ports.KnowledgeEmail, Ref: id}, Fingerprint: "fp"}, chunks)
		})
	step(sc, `^the file "([^"]+)" is indexed with (\d+) chunks "([^"]+)"$`, func(ctx context.Context, path string, n int, text string) error {
		w, err := world()
		if err != nil {
			return err
		}
		chunks := make([]ports.KnowledgeChunk, n)
		for i := range chunks {
			chunks[i] = ports.KnowledgeChunk{Text: text, Vector: embeddertest.Vector(text, w.model.Dimensions)}
		}
		w.begin()
		return w.index.Upsert(ctx, ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: ports.KnowledgeFile, Ref: path}, Fingerprint: "fp"}, chunks)
	})
	step(sc, `^a source of kind "([^"]+)" with the reference "([^"]+)" is indexed with the chunk "([^"]+)"$`, func(ctx context.Context, kind, ref, text string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.begin()
		w.err = w.index.Upsert(ctx, ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: kind, Ref: ref}, Fingerprint: "fp"},
			[]ports.KnowledgeChunk{{Text: text, Vector: embeddertest.Vector(text, w.model.Dimensions)}})
		return nil
	})
	step(sc, `^the index lists a source of kind "([^"]+)" with the reference "([^"]+)"$`, func(ctx context.Context, kind, ref string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.err != nil {
			return fmt.Errorf("indexing failed: %w", w.err)
		}
		sources, err := w.index.Sources(ctx)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(sources, func(s ports.KnowledgeSource) bool { return s.Kind == kind && s.Ref == ref && s.Chunks == 1 }) {
			return fmt.Errorf("no %s source %q of one chunk in %+v", kind, ref, sources)
		}
		return nil
	})
	step(sc, `^indexing fails because the kind is unknown$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if !errors.Is(w.err, ports.ErrKnowledgeUnknownKind) {
			return fmt.Errorf("error %w, want an unknown kind", w.err)
		}
		return nil
	})
	step(sc, `^the index is searched for "([^"]+)", (\d+) results at most, (.+)$`, func(ctx context.Context, q string, limit int, desc string) error {
		w, err := world()
		if err != nil {
			return err
		}
		f, err := parseFilter(desc)
		if err != nil {
			return err
		}
		w.begin()
		w.hits, w.err = w.index.Search(ctx, ports.KnowledgeQuery{
			Text: q, Vector: embeddertest.Vector(q, w.model.Dimensions), Limit: limit, Filter: f,
		})
		return nil
	})
	step(sc, `^the results come from:$`, func(table *godog.Table) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.err != nil {
			return fmt.Errorf("search failed: %w", w.err)
		}
		var got, want []string
		for _, h := range w.hits {
			if s := h.Kind + " " + h.Ref; !slices.Contains(got, s) {
				got = append(got, s)
			}
		}
		for _, row := range table.Rows[1:] {
			want = append(want, row.Cells[0].Value+" "+row.Cells[1].Value)
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			return fmt.Errorf("results from %v, want %v", got, want)
		}
		return nil
	})
	step(sc, `^the first result has the account "([^"]*)", the folder "([^"]*)", the sender "([^"]*)" and the date "([^"]*)"$`,
		func(account, folder, sender, date string) error {
			w, err := world()
			if err != nil {
				return err
			}
			if w.err != nil || len(w.hits) == 0 {
				return fmt.Errorf("results %+v, error %w", w.hits, w.err)
			}
			at, err := day(date)
			if err != nil {
				return err
			}
			want := ports.KnowledgeMeta{Account: account, Folders: names(folder), Sender: sender, Date: at}
			if got := w.hits[0].Meta; got.Account != want.Account || !slices.Equal(got.Folders, want.Folders) || got.Sender != want.Sender || !got.Date.Equal(want.Date) {
				return fmt.Errorf("metadata %+v, want %+v", got, want)
			}
			return nil
		})
}
