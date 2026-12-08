package brokerc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"

	"github.com/twmb/franz-go/pkg/sr"
)

// The Schema Registry page (US-P111.2.1, SCR-KAFKA-SCHEMAS). The registry is
// the one the connection's sr.* names; a connection without one isn't an
// error, its page only says how to add it (AC6). Each call opens a client and
// closes it: the registry is HTTP and the brokers stay out of it.

// SchemaList is the registry's subjects, soft-deleted ones included.
// Configured is false when the connection names no registry.
type SchemaList struct {
	Configured    bool            `json:"configured"`
	URL           string          `json:"url,omitempty"`
	Compatibility string          `json:"compatibility,omitempty"` // the global level
	Subjects      []SchemaSubject `json:"subjects"`
}

// SchemaSubject is a subject as the list shows it: its newest version, that
// version's type, and the subject's own compatibility ("": the global one
// applies). Deleted: soft deleted, so a hard delete is open.
type SchemaSubject struct {
	Subject       string `json:"subject"`
	Version       int    `json:"version"`
	ID            int    `json:"id"`
	Type          string `json:"type"` // AVRO, PROTOBUF or JSON
	Compatibility string `json:"compatibility,omitempty"`
	Deleted       bool   `json:"deleted,omitempty"`
}

// SchemaRef is a schema's reference to another subject's version.
type SchemaRef struct {
	Name    string `json:"name"`
	Subject string `json:"subject"`
	Version int    `json:"version"`
}

// SchemaVersion is one version of a subject, its schema formatted.
type SchemaVersion struct {
	Version    int         `json:"version"`
	ID         int         `json:"id"`
	Type       string      `json:"type"`
	Schema     string      `json:"schema"`
	References []SchemaRef `json:"references"`
	Deleted    bool        `json:"deleted,omitempty"`
}

// SchemaSubjectInfo is a subject with every version, soft-deleted ones too.
type SchemaSubjectInfo struct {
	Subject       string          `json:"subject"`
	Compatibility string          `json:"compatibility,omitempty"` // its own; "": Global applies
	Global        string          `json:"global"`
	Deleted       bool            `json:"deleted,omitempty"`
	Versions      []SchemaVersion `json:"versions"`
}

// SchemaCreateReq registers a schema: a new subject, or a new version of one.
type SchemaCreateReq struct {
	Subject    string      `json:"subject"`
	Type       string      `json:"type"` // AVRO (also ""), PROTOBUF or JSON
	Schema     string      `json:"schema"`
	References []SchemaRef `json:"references,omitempty"`
}

// SchemaDeleteReq deletes a version (Version > 0) or a whole subject. A hard
// delete (Permanent) needs the subject's name typed in Confirm, and the
// registry takes it only for what is soft deleted already (AC5).
type SchemaDeleteReq struct {
	Subject   string `json:"subject"`
	Version   int    `json:"version,omitempty"`
	Permanent bool   `json:"permanent,omitempty"`
	Confirm   string `json:"confirm,omitempty"`
}

// ErrNoRegistry is a call that needs the registry, on a connection without one.
var ErrNoRegistry = errors.New("this connection names no Schema Registry: add its URL in the connection's Schema Registry section")

// registry is a client of the connection's Schema Registry.
type registry struct {
	cl   *sr.Client
	tr   *http.Transport
	url  string
	what string // "Schema Registry at <url>", for the errors
}

// openRegistry is a client of the registry s names; nil when it names none.
func openRegistry(s Spec) (*registry, error) {
	svcs, err := s.Services()
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(svcs, func(sv Service) bool { return sv.Kind == SchemaRegistry })
	if i < 0 {
		return nil, nil
	}
	sv := svcs[i]
	what := sv.label() + " at " + sv.URL
	if u, err := url.Parse(sv.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("%s: not an http:// or https:// URL", what)
	}
	tr, err := sv.transport()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", what, err)
	}
	opts := []sr.ClientOpt{
		sr.URLs(strings.TrimRight(sv.URL, "/")),
		sr.HTTPClient(&http.Client{Transport: tr, Timeout: serviceTimeout}), // NFR-P111.3: each request
		sr.UserAgent("melaio"),
	}
	switch strings.ToLower(sv.Auth) {
	case "", "none":
	case "basic":
		opts = append(opts, sr.BasicAuth(sv.User, sv.Password))
	case "bearer":
		opts = append(opts, sr.BearerToken(sv.Token))
	default:
		return nil, fmt.Errorf("%s: unknown auth=%s — basic or bearer", what, sv.Auth)
	}
	cl, err := sr.NewClient(opts...)
	if err != nil {
		tr.CloseIdleConnections()
		return nil, fmt.Errorf("%s: %w", what, err)
	}
	return &registry{cl: cl, tr: tr, url: sv.URL, what: what}, nil
}

// needRegistry is openRegistry for a call that can't do without one.
func needRegistry(s Spec) (*registry, error) {
	r, err := openRegistry(s)
	if err == nil && r == nil {
		err = ErrNoRegistry
	}
	return r, err
}

func (r *registry) close() { r.tr.CloseIdleConnections() }

// fail is how a call to the registry failed: the registry's own message when
// it answered one (AC3: a schema it refuses, word for word), else which
// service didn't answer and why.
func (r *registry) fail(err error) error {
	if err == nil {
		return nil
	}
	var re *sr.ResponseError
	if errors.As(err, &re) {
		return re
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		if ue.Timeout() {
			return fmt.Errorf("%s didn't answer in %s", r.what, serviceTimeout)
		}
		err = ue.Err
	}
	return fmt.Errorf("%s: %w", r.what, err)
}

func notFound(err error) bool {
	var re *sr.ResponseError
	return errors.As(err, &re) && re.StatusCode == http.StatusNotFound
}

// compat is a subject's own compatibility level, "" when it has none (the
// global one applies); subject "": the global level.
func (r *registry) compat(ctx context.Context, subject string) (string, error) {
	res := r.cl.Compatibility(ctx, subject)[0]
	if res.Err != nil {
		if subject != sr.GlobalSubject && notFound(res.Err) {
			return "", nil
		}
		return "", r.fail(res.Err)
	}
	return res.Level.String(), nil
}

// latest is a subject's newest version; for a soft-deleted subject, the
// newest of its deleted versions.
func (r *registry) latest(ctx context.Context, subject string, deleted bool) (sr.SubjectSchema, error) {
	if !deleted {
		ss, err := r.cl.SchemaByVersion(ctx, subject, -1)
		return ss, r.fail(err)
	}
	dctx := sr.WithParams(ctx, sr.ShowDeleted)
	vs, err := r.cl.SubjectVersions(dctx, subject)
	if err != nil || len(vs) == 0 {
		return sr.SubjectSchema{}, r.fail(err)
	}
	ss, err := r.cl.SchemaByVersion(dctx, subject, slices.Max(vs))
	return ss, r.fail(err)
}

// each runs f for 0…n-1, a few at a time; the first error is the answer.
func each(n int, f func(i int) error) error {
	errs := make([]error, n)
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for i := range n {
		sem <- struct{}{}
		wg.Go(func() {
			defer func() { <-sem }()
			errs[i] = f(i)
		})
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func versionOf(ss sr.SubjectSchema, deleted bool) SchemaVersion {
	refs := make([]SchemaRef, len(ss.References))
	for i, x := range ss.References {
		refs[i] = SchemaRef(x)
	}
	return SchemaVersion{Version: ss.Version, ID: ss.ID, Type: ss.Type.String(), Schema: formatSchema(ss.Type, ss.Schema.Schema), References: refs, Deleted: deleted}
}

// formatSchema indents an Avro or JSON schema; Protobuf (and what isn't JSON)
// stays as the registry has it.
func formatSchema(t sr.SchemaType, text string) string {
	if t == sr.TypeProtobuf {
		return text
	}
	var b bytes.Buffer
	if json.Indent(&b, []byte(text), "", "  ") != nil {
		return text
	}
	return b.String()
}

// Schemas lists the registry's subjects with their newest version, its type
// and the subject's compatibility, and the global compatibility (AC1). With no
// registry named, Configured is false and nothing is an error (AC6).
func Schemas(ctx context.Context, s Spec) (SchemaList, error) {
	r, err := openRegistry(s)
	if err != nil || r == nil {
		return SchemaList{Subjects: []SchemaSubject{}}, err
	}
	defer r.close()
	global, err := r.compat(ctx, sr.GlobalSubject)
	if err != nil {
		return SchemaList{}, err
	}
	live, err := r.cl.Subjects(ctx)
	if err != nil {
		return SchemaList{}, r.fail(err)
	}
	all, err := r.cl.Subjects(sr.WithParams(ctx, sr.ShowDeleted))
	if err != nil {
		return SchemaList{}, r.fail(err)
	}
	active := make(map[string]bool, len(live))
	for _, name := range live {
		active[name] = true
	}
	slices.Sort(all)
	rows := make([]SchemaSubject, len(all))
	err = each(len(all), func(i int) error {
		row := SchemaSubject{Subject: all[i], Deleted: !active[all[i]]}
		ss, err := r.latest(ctx, row.Subject, row.Deleted)
		if err != nil {
			return err
		}
		row.Version, row.ID, row.Type = ss.Version, ss.ID, ss.Type.String()
		row.Compatibility, err = r.compat(ctx, row.Subject)
		rows[i] = row
		return err
	})
	if err != nil {
		return SchemaList{}, err
	}
	return SchemaList{Configured: true, URL: r.url, Compatibility: global, Subjects: rows}, nil
}

// SchemaSubjectOf is a subject with every version, soft-deleted ones marked,
// each schema formatted with its references (AC2), and its compatibility.
func SchemaSubjectOf(ctx context.Context, s Spec, subject string) (SchemaSubjectInfo, error) {
	r, err := needRegistry(s)
	if err != nil {
		return SchemaSubjectInfo{}, err
	}
	defer r.close()
	dctx := sr.WithParams(ctx, sr.ShowDeleted)
	all, err := r.cl.SubjectVersions(dctx, subject)
	if err != nil {
		return SchemaSubjectInfo{}, r.fail(err)
	}
	out := SchemaSubjectInfo{Subject: subject, Versions: make([]SchemaVersion, len(all))}
	live, err := r.cl.SubjectVersions(ctx, subject)
	if notFound(err) {
		out.Deleted, err = true, nil // every version is soft deleted
	}
	if err != nil {
		return SchemaSubjectInfo{}, r.fail(err)
	}
	slices.Sort(all)
	err = each(len(all), func(i int) error {
		ss, err := r.cl.SchemaByVersion(dctx, subject, all[i])
		out.Versions[i] = versionOf(ss, !slices.Contains(live, all[i]))
		return r.fail(err)
	})
	if err != nil {
		return SchemaSubjectInfo{}, err
	}
	if out.Compatibility, err = r.compat(ctx, subject); err != nil {
		return SchemaSubjectInfo{}, err
	}
	if out.Global, err = r.compat(ctx, sr.GlobalSubject); err != nil {
		return SchemaSubjectInfo{}, err
	}
	return out, nil
}

// CreateSchema registers a schema under a subject: the subject's first
// version or its next one. A schema the registry refuses (not compatible,
// not valid) comes back in the registry's own words, and no version is made
// (AC3).
func CreateSchema(ctx context.Context, s Spec, req SchemaCreateReq) (SchemaVersion, error) {
	subject := strings.TrimSpace(req.Subject)
	if subject == "" {
		return SchemaVersion{}, errors.New("a schema needs its subject")
	}
	if strings.TrimSpace(req.Schema) == "" {
		return SchemaVersion{}, errors.New("the schema is empty")
	}
	var t sr.SchemaType
	if err := t.UnmarshalText([]byte(req.Type)); err != nil {
		return SchemaVersion{}, err
	}
	r, err := needRegistry(s)
	if err != nil {
		return SchemaVersion{}, err
	}
	defer r.close()
	refs := make([]sr.SchemaReference, len(req.References))
	for i, x := range req.References {
		refs[i] = sr.SchemaReference(x)
	}
	ss, err := r.cl.CreateSchema(ctx, subject, sr.Schema{Schema: req.Schema, Type: t, References: refs})
	if err != nil {
		return SchemaVersion{}, r.fail(err)
	}
	return versionOf(ss, false), nil
}

// DeleteSchema soft or hard deletes a version or a whole subject (AC5).
func DeleteSchema(ctx context.Context, s Spec, req SchemaDeleteReq) error {
	if req.Subject == "" {
		return errors.New("name the subject to delete")
	}
	if req.Permanent && req.Confirm != req.Subject {
		return fmt.Errorf("type the subject's name, %s, to delete it for good", req.Subject)
	}
	r, err := needRegistry(s)
	if err != nil {
		return err
	}
	defer r.close()
	how := sr.SoftDelete
	if req.Permanent {
		how = sr.HardDelete
	}
	if req.Version > 0 {
		return r.fail(r.cl.DeleteSchema(ctx, req.Subject, req.Version, how))
	}
	_, err = r.cl.DeleteSubject(ctx, req.Subject, how)
	return r.fail(err)
}

// SetSchemaCompat sets a subject's compatibility, or the global one (subject
// ""); level "" drops a subject's own so the global one applies. It answers
// the level the registry has after it (AC4).
func SetSchemaCompat(ctx context.Context, s Spec, subject, level string) (string, error) {
	var l sr.CompatibilityLevel
	if level != "" {
		if err := l.UnmarshalText([]byte(level)); err != nil {
			return "", err
		}
	} else if subject == sr.GlobalSubject {
		return "", errors.New("pick the global compatibility level")
	}
	r, err := needRegistry(s)
	if err != nil {
		return "", err
	}
	defer r.close()
	var res sr.CompatibilityResult
	if level == "" {
		res = r.cl.ResetCompatibility(ctx, subject)[0]
		if notFound(res.Err) {
			res.Err = nil // it had none
		}
	} else {
		res = r.cl.SetCompatibility(ctx, sr.SetCompatibility{Level: l}, subject)[0]
	}
	if res.Err != nil {
		return "", r.fail(res.Err)
	}
	return r.compat(ctx, subject)
}
