// SPDX-License-Identifier: Apache-2.0

// S3 endpoints (driver s3): the bucket and object browser, object metadata and
// tags, and bucket management, over the s3c client and a saved connection.

package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/melaio/melaio-web-db/internal/audit"
	"github.com/melaio/melaio-web-db/internal/authz"
	"github.com/melaio/melaio-web-db/internal/s3c"
)

// s3Req is every S3 endpoint's body: the connection (the UI sends "connection"
// for an id-first call, "id" inside a request struct) and its fields.
type s3Req struct {
	Connection   string            `json:"connection"`
	ID           string            `json:"id"`
	Bucket       string            `json:"bucket"`
	Key          string            `json:"key"`
	Name         string            `json:"name"`
	Region       string            `json:"region"`
	Prefix       string            `json:"prefix,omitempty"`
	Token        string            `json:"token,omitempty"`
	NewKey       string            `json:"newKey"`
	Method       string            `json:"method"`
	Seconds      int               `json:"seconds"`
	ContentType  string            `json:"contentType"`
	CacheControl string            `json:"cacheControl"`
	Metadata     map[string]string `json:"metadata"`
	Tags         []s3c.Tag         `json:"tags"`
	Keys         []string          `json:"keys"`
	DstBucket    string            `json:"dstBucket"`
	DstPrefix    string            `json:"dstPrefix,omitempty"`
	Move         bool              `json:"move,omitempty"`
}

func (in s3Req) connection() string {
	if in.Connection != "" {
		return in.Connection
	}
	return in.ID
}

// API-DB-S3-BUCKETS: POST /api/db/s3/buckets
func (a *API) s3Buckets(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in s3Req
	if !readJSON(w, r, &in) {
		return
	}
	d, ok := a.authorizeConnection(w, r, s, in.connection(), "", authz.Browse, "")
	if !ok {
		return
	}
	a.withS3(w, r, in.connection(), d.Profile, func(ctx context.Context, cl *s3c.Client) error {
		// The connection names its buckets: show those, without ListBuckets (the key may not be allowed it).
		if known := cl.KnownBuckets(); known != nil {
			writeJSON(w, http.StatusOK, s3c.BucketList{Buckets: known, Fixed: true})
			return nil
		}
		bs, err := cl.ListBuckets(ctx)
		if err != nil {
			var se *s3c.Error
			if errors.As(err, &se) && se.Kind == s3c.KindDenied {
				writeJSON(w, http.StatusOK, s3c.BucketList{Buckets: []s3c.Bucket{}, ListDenied: true, Error: se.Msg})
				return nil
			}
			return err
		}
		writeJSON(w, http.StatusOK, s3c.BucketList{Buckets: bs})
		return nil
	})
}

// API-DB-S3-CHECK-BUCKET: POST /api/db/s3/check-bucket
func (a *API) s3CheckBucket(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in s3Req
	if !readJSON(w, r, &in) {
		return
	}
	d, ok := a.authorizeConnection(w, r, s, in.connection(), "", authz.Browse, "")
	if !ok {
		return
	}
	a.withS3(w, r, in.connection(), d.Profile, func(ctx context.Context, cl *s3c.Client) error {
		b, err := cl.CheckBucket(ctx, in.Bucket)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, b)
		return nil
	})
}

// API-DB-S3-OBJECTS: POST /api/db/s3/objects
func (a *API) s3Objects(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in s3Req
	if !readJSON(w, r, &in) {
		return
	}
	d, ok := a.authorizeConnection(w, r, s, in.connection(), "", authz.Browse, "")
	if !ok {
		return
	}
	a.withS3(w, r, in.connection(), d.Profile, func(ctx context.Context, cl *s3c.Client) error {
		l, err := cl.ListObjects(ctx, in.Bucket, in.Prefix, in.Token, s3c.PageSize)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, l)
		return nil
	})
}

// API-DB-S3-HEAD: POST /api/db/s3/head
func (a *API) s3Head(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in s3Req
	if !readJSON(w, r, &in) {
		return
	}
	d, ok := a.authorizeConnection(w, r, s, in.connection(), "", authz.Browse, "")
	if !ok {
		return
	}
	a.withS3(w, r, in.connection(), d.Profile, func(ctx context.Context, cl *s3c.Client) error {
		h, err := cl.HeadObject(ctx, in.Bucket, in.Key)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, h)
		return nil
	})
}

// API-DB-S3-PREVIEW: POST /api/db/s3/preview
func (a *API) s3Preview(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in s3Req
	if !readJSON(w, r, &in) {
		return
	}
	d, ok := a.authorizeConnection(w, r, s, in.connection(), "", authz.Browse, "")
	if !ok {
		return
	}
	a.withS3(w, r, in.connection(), d.Profile, func(ctx context.Context, cl *s3c.Client) error {
		p, err := cl.Preview(ctx, in.Bucket, in.Key)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, p)
		return nil
	})
}

// API-DB-S3-PRESIGN: POST /api/db/s3/presign
func (a *API) s3Presign(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in s3Req
	if !readJSON(w, r, &in) {
		return
	}
	m := strings.ToUpper(strings.TrimSpace(in.Method))
	fn := authz.Browse
	if m == "PUT" {
		fn = authz.Write
	}
	d, ok := a.authorizeConnection(w, r, s, in.connection(), "", fn, "")
	if !ok {
		return
	}
	if m != "GET" && m != "PUT" {
		writeError(w, http.StatusBadRequest, "a presigned link reads (GET) or replaces (PUT) an object")
		return
	}
	a.withS3(w, r, in.connection(), d.Profile, func(ctx context.Context, cl *s3c.Client) error {
		link, err := cl.Presign(ctx, in.Bucket, in.Key, m, time.Duration(in.Seconds)*time.Second)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, link)
		return nil
	})
}

// sentWriter counts what went out, to tell whether an error can still be answered.
type sentWriter struct {
	w io.Writer
	n int64
}

func (s *sentWriter) Write(p []byte) (int, error) {
	n, err := s.w.Write(p)
	s.n += int64(n)
	return n, err
}

// API-DB-S3-DOWNLOAD: POST /api/db/s3/download
//
// One object is answered as it is; several keys, or a prefix (ending in "/"),
// as a zip. Both are streamed from the bucket. X-Download-Total and
// X-Download-Files give the objects' bytes and count for a progress bar. Browse
// is enough, as for a presigned GET link. A failure once bytes went out aborts
// the connection, so a cut file never passes for a whole one.
func (a *API) s3Download(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in s3Req
	if !readJSON(w, r, &in) {
		return
	}
	d, ok := a.authorizeConnection(w, r, s, in.connection(), "", authz.Browse, "")
	if !ok {
		return
	}
	if len(in.Keys) == 0 {
		writeError(w, http.StatusBadRequest, "pick what to download")
		return
	}
	a.withS3(w, r, in.connection(), d.Profile, func(ctx context.Context, cl *s3c.Client) error {
		plan, err := cl.PlanDownload(ctx, in.Bucket, in.Keys, "")
		if err != nil {
			return err
		}
		if len(plan) == 0 {
			return errors.New("nothing to download: the folders hold no objects")
		}
		var total int64
		for _, p := range plan {
			total += p.Size
		}
		if rec, ok := audit.From(r.Context()); ok {
			rec.SetDB(in.connection(), "", string(authz.Browse), d.Profile,
				fmt.Sprintf("-- downloaded %s from %s (%d objects, %d bytes)", strings.Join(in.Keys, ", "), in.Bucket, len(plan), total))
		}
		single := len(in.Keys) == 1 && !strings.HasSuffix(in.Keys[0], "/")
		h := w.Header()
		h.Set("Content-Disposition", "attachment")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Download-Total", strconv.FormatInt(total, 10))
		h.Set("X-Download-Files", strconv.Itoa(len(plan)))
		out := &sentWriter{w: w}
		if single {
			h.Set("Content-Type", "application/octet-stream")
			h.Set("Content-Length", strconv.FormatInt(total, 10))
			err = cl.WriteObject(ctx, out, in.Bucket, plan[0].Key)
		} else {
			h.Set("Content-Type", "application/zip")
			err = cl.WriteZip(ctx, out, in.Bucket, plan)
		}
		if err != nil && out.n > 0 {
			panic(http.ErrAbortHandler)
		}
		if err != nil {
			h.Del("Content-Disposition")
			h.Del("Content-Length")
		}
		return err
	})
}

// API-DB-S3-SET-META: POST /api/db/s3/set-meta
func (a *API) s3SetMeta(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in s3Req
	if !readJSON(w, r, &in) {
		return
	}
	d, ok := a.authorizeConnection(w, r, s, in.connection(), "", authz.Write, "")
	if !ok {
		return
	}
	a.withS3(w, r, in.connection(), d.Profile, func(ctx context.Context, cl *s3c.Client) error {
		h, err := cl.SetObjectMeta(ctx, in.Bucket, in.Key, s3c.ObjectMeta{ContentType: in.ContentType, CacheControl: in.CacheControl, Metadata: in.Metadata})
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, h)
		return nil
	})
}

// API-DB-S3-SET-TAGS: POST /api/db/s3/set-tags
func (a *API) s3SetTags(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in s3Req
	if !readJSON(w, r, &in) {
		return
	}
	d, ok := a.authorizeConnection(w, r, s, in.connection(), "", authz.Write, "")
	if !ok {
		return
	}
	a.withS3(w, r, in.connection(), d.Profile, func(ctx context.Context, cl *s3c.Client) error {
		if err := cl.SetObjectTags(ctx, in.Bucket, in.Key, in.Tags); err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return nil
	})
}

// API-DB-S3-DELETE-PREVIEW: POST /api/db/s3/delete-preview
func (a *API) s3DeletePreview(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in s3Req
	if !readJSON(w, r, &in) {
		return
	}
	d, ok := a.authorizeConnection(w, r, s, in.connection(), "", authz.Browse, "")
	if !ok {
		return
	}
	a.withS3(w, r, in.connection(), d.Profile, func(ctx context.Context, cl *s3c.Client) error {
		keys, err := cl.PlanDelete(ctx, in.Bucket, in.Keys)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, keys)
		return nil
	})
}

// API-DB-S3-DELETE: POST /api/db/s3/delete
func (a *API) s3Delete(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in s3Req
	if !readJSON(w, r, &in) {
		return
	}
	d, ok := a.authorizeConnection(w, r, s, in.connection(), "", authz.Write, "")
	if !ok {
		return
	}
	a.withS3(w, r, in.connection(), d.Profile, func(ctx context.Context, cl *s3c.Client) error {
		keys, err := cl.PlanDelete(ctx, in.Bucket, in.Keys)
		if err != nil {
			return err
		}
		if len(keys) == 0 {
			return errors.New("nothing to delete: the folders hold no objects")
		}
		n, err := cl.DeleteObjects(ctx, in.Bucket, keys)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, n)
		return nil
	})
}

// API-DB-S3-COPY: POST /api/db/s3/copy
func (a *API) s3Copy(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in s3Req
	if !readJSON(w, r, &in) {
		return
	}
	d, ok := a.authorizeConnection(w, r, s, in.connection(), "", authz.Write, "")
	if !ok {
		return
	}
	a.withS3(w, r, in.connection(), d.Profile, func(ctx context.Context, cl *s3c.Client) error {
		n, err := cl.CopyObjects(ctx, in.Bucket, in.Keys, s3c.CopyTarget{Bucket: in.DstBucket, Prefix: in.DstPrefix}, in.Move)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, n)
		return nil
	})
}

// API-DB-S3-RENAME: POST /api/db/s3/rename
func (a *API) s3Rename(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in s3Req
	if !readJSON(w, r, &in) {
		return
	}
	d, ok := a.authorizeConnection(w, r, s, in.connection(), "", authz.Write, "")
	if !ok {
		return
	}
	a.withS3(w, r, in.connection(), d.Profile, func(ctx context.Context, cl *s3c.Client) error {
		if err := cl.RenameObject(ctx, in.Bucket, in.Key, in.NewKey); err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return nil
	})
}

// API-DB-S3-MKDIR: POST /api/db/s3/mkdir
func (a *API) s3Mkdir(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in s3Req
	if !readJSON(w, r, &in) {
		return
	}
	d, ok := a.authorizeConnection(w, r, s, in.connection(), "", authz.Write, "")
	if !ok {
		return
	}
	a.withS3(w, r, in.connection(), d.Profile, func(ctx context.Context, cl *s3c.Client) error {
		k, err := cl.CreateFolder(ctx, in.Bucket, in.Key)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, k)
		return nil
	})
}

// API-DB-S3-CREATE-BUCKET: POST /api/db/s3/create-bucket
func (a *API) s3CreateBucket(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in s3Req
	if !readJSON(w, r, &in) {
		return
	}
	d, ok := a.authorizeConnection(w, r, s, in.connection(), "", authz.Write, "")
	if !ok {
		return
	}
	a.withS3(w, r, in.connection(), d.Profile, func(ctx context.Context, cl *s3c.Client) error {
		b, err := cl.CreateBucket(ctx, in.Name, in.Region)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, b)
		return nil
	})
}

// API-DB-S3-DELETE-BUCKET: POST /api/db/s3/delete-bucket
func (a *API) s3DeleteBucket(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in s3Req
	if !readJSON(w, r, &in) {
		return
	}
	d, ok := a.authorizeConnection(w, r, s, in.connection(), "", authz.Write, "")
	if !ok {
		return
	}
	a.withS3(w, r, in.connection(), d.Profile, func(ctx context.Context, cl *s3c.Client) error {
		if err := cl.DeleteBucket(ctx, in.Bucket); err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return nil
	})
}

// withS3 opens the connection's profile, runs fn and closes both. fn writes the
// response; an error is answered as a database error.
func (a *API) withS3(w http.ResponseWriter, r *http.Request, connectionID, profile string, fn func(context.Context, *s3c.Client) error) {
	cl, tunnel, err := a.connections.OpenS3Profile(r.Context(), connectionID, profile)
	if err != nil {
		if tunnel != nil {
			_ = tunnel.Close()
		}
		a.dbError(w, err)
		return
	}
	defer func() {
		cl.Close()
		if tunnel != nil {
			_ = tunnel.Close()
		}
	}()
	if err := fn(r.Context(), cl); err != nil {
		a.dbError(w, err)
	}
}
