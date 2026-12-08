package brokerc

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
)

// The Redpanda Admin API of a Kafka connection (US-P111.7.1/AC4): data
// transforms (listed with their status by partition, deleted), the
// partition balancer's status, and debug bundles (started, downloaded).
// Building or deploying a transform is out of scope (P111).

// ErrNoRedpandaAdmin is a Redpanda call on a connection that names no Admin API.
var ErrNoRedpandaAdmin = errors.New("this connection names no Redpanda Admin API: add its URL in the connection's Redpanda Admin API section")

// RedpandaState is what the Redpanda page shows; each part that failed says
// why in its own error and the others still show (AC5). Configured is false
// when the connection names no Admin API.
type RedpandaState struct {
	Configured      bool                `json:"configured"`
	URL             string              `json:"url,omitempty"`
	Transforms      []RedpandaTransform `json:"transforms"`
	TransformsError string              `json:"transformsError,omitempty"`
	Balancer        *PartitionBalancer  `json:"balancer,omitempty"`
	BalancerError   string              `json:"balancerError,omitempty"`
	Bundle          *DebugBundle        `json:"bundle,omitempty"` // the last debug bundle; nil: none yet
	BundleError     string              `json:"bundleError,omitempty"`
}

// RedpandaTransform is a data transform and how each partition runs it. Env
// is its environment's keys: the values stay on the cluster (NFR-P111.4).
type RedpandaTransform struct {
	Name       string               `json:"name"`
	Input      string               `json:"input"`
	Outputs    []string             `json:"outputs"`
	Env        []string             `json:"env,omitempty"`
	Partitions []TransformPartition `json:"partitions"`
}

// TransformPartition is a transform on one partition.
type TransformPartition struct {
	Node      int    `json:"node"`
	Partition int    `json:"partition"`
	Status    string `json:"status"` // running, inactive, errored, unknown
	Lag       int64  `json:"lag"`
}

// PartitionBalancer is the partition balancer's status.
type PartitionBalancer struct {
	Status               string `json:"status"` // off, ready, starting, in_progress, stalled
	SecondsSinceLastTick int64  `json:"secondsSinceLastTick"`
	Reassignments        int    `json:"reassignments"`
	UnavailableNodes     []int  `json:"unavailableNodes"`
	OverDiskLimitNodes   []int  `json:"overDiskLimitNodes"`
}

// DebugBundle is a debug bundle's job.
type DebugBundle struct {
	JobID    string `json:"jobId"`
	Status   string `json:"status"` // running, success, error
	Filename string `json:"filename,omitempty"`
	Size     int64  `json:"size,omitempty"`
}

func orEmpty(ns []int) []int {
	if ns == nil {
		return []int{}
	}
	return ns
}

// RedpandaOf is the transforms, the balancer and the last debug bundle, asked
// at once (AC4). With no rpadmin.url, Configured is false and nothing is an error.
func RedpandaOf(ctx context.Context, s Spec) (RedpandaState, error) {
	out := RedpandaState{Transforms: []RedpandaTransform{}}
	sv, ok, err := serviceOf(s, RedpandaAdmin)
	if err != nil || !ok {
		return out, err
	}
	out.Configured, out.URL = true, sv.URL
	var wg sync.WaitGroup
	wg.Go(func() {
		var raw []struct {
			Name    string   `json:"name"`
			Input   string   `json:"input_topic"`
			Outputs []string `json:"output_topics"`
			Status  []struct {
				Node      int    `json:"node_id"`
				Partition int    `json:"partition"`
				Status    string `json:"status"`
				Lag       int64  `json:"lag"`
			} `json:"status"`
			Env []struct {
				Key string `json:"key"`
			} `json:"environment"`
		}
		if err := sv.call(ctx, http.MethodGet, "/v1/transform", nil, &raw); err != nil {
			out.TransformsError = err.Error()
			return
		}
		for _, x := range raw {
			tf := RedpandaTransform{Name: x.Name, Input: x.Input, Outputs: x.Outputs, Partitions: []TransformPartition{}}
			if tf.Outputs == nil {
				tf.Outputs = []string{}
			}
			for _, e := range x.Env {
				tf.Env = append(tf.Env, e.Key)
			}
			for _, p := range x.Status {
				tf.Partitions = append(tf.Partitions, TransformPartition(p))
			}
			slices.SortFunc(tf.Partitions, func(a, b TransformPartition) int { return a.Partition - b.Partition })
			out.Transforms = append(out.Transforms, tf)
		}
		slices.SortFunc(out.Transforms, func(a, b RedpandaTransform) int { return strings.Compare(a.Name, b.Name) })
	})
	wg.Go(func() {
		var b struct {
			Status     string `json:"status"`
			Violations struct {
				Unavailable []int `json:"unavailable_nodes"`
				OverDisk    []int `json:"over_disk_limit_nodes"`
			} `json:"violations"`
			SinceTick     int64 `json:"seconds_since_last_tick"`
			Reassignments int   `json:"current_reassignments_count"`
		}
		if err := sv.call(ctx, http.MethodGet, "/v1/cluster/partition_balancer/status", nil, &b); err != nil {
			out.BalancerError = err.Error()
			return
		}
		out.Balancer = &PartitionBalancer{Status: b.Status, SecondsSinceLastTick: b.SinceTick, Reassignments: b.Reassignments,
			UnavailableNodes: orEmpty(b.Violations.Unavailable), OverDiskLimitNodes: orEmpty(b.Violations.OverDisk)}
	})
	wg.Go(func() {
		var b struct {
			JobID    string `json:"job_id"`
			Status   string `json:"status"`
			Filename string `json:"filename"`
			Size     int64  `json:"file_size"`
		}
		err := sv.call(ctx, http.MethodGet, "/v1/debug/bundle", nil, &b)
		switch {
		case answered(err, http.StatusNotFound), answered(err, http.StatusConflict): // none yet: Redpanda answers 409 "never started"
		case err != nil:
			out.BundleError = err.Error()
		default:
			out.Bundle = &DebugBundle{JobID: b.JobID, Status: b.Status, Filename: b.Filename, Size: b.Size}
		}
	})
	wg.Wait()
	return out, nil
}

// DeleteTransform deletes a data transform (AC4).
func DeleteTransform(ctx context.Context, s Spec, name string) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("name the transform to delete")
	}
	sv, err := needService(s, RedpandaAdmin, ErrNoRedpandaAdmin)
	if err != nil {
		return err
	}
	return sv.call(ctx, http.MethodDelete, "/v1/transform/"+url.PathEscape(name), nil, nil)
}

// StartDebugBundle starts a debug bundle on the cluster (AC4); RedpandaOf
// follows it until its file is there to download.
func StartDebugBundle(ctx context.Context, s Spec) (DebugBundle, error) {
	sv, err := needService(s, RedpandaAdmin, ErrNoRedpandaAdmin)
	if err != nil {
		return DebugBundle{}, err
	}
	id := newUUID()
	var b struct {
		JobID string `json:"job_id"`
	}
	if err := sv.call(ctx, http.MethodPost, "/v1/debug/bundle", map[string]string{"job_id": id}, &b); err != nil {
		return DebugBundle{}, err
	}
	if b.JobID != "" {
		id = b.JobID
	}
	return DebugBundle{JobID: id, Status: "running"}, nil
}

// DownloadDebugBundle writes a debug bundle's file to w (AC4): its bytes.
// serviceTimeout bounds the wait for it to start, not its length.
func DownloadDebugBundle(ctx context.Context, s Spec, filename string, w io.Writer) (int64, error) {
	if filename == "" || strings.ContainsAny(filename, `/\`) || strings.Contains(filename, "..") {
		return 0, fmt.Errorf("%q isn't a debug bundle's file", filename)
	}
	sv, err := needService(s, RedpandaAdmin, ErrNoRedpandaAdmin)
	if err != nil {
		return 0, err
	}
	res, done, err := sv.stream(ctx, http.MethodGet, "/v1/debug/bundle/file/"+url.PathEscape(filename), nil, "*/*")
	if err != nil {
		return 0, err
	}
	defer done()
	n, err := io.Copy(w, res.Body)
	if err != nil {
		return n, fmt.Errorf("%s: %w", sv.what(), err)
	}
	return n, nil
}

// newUUID is a random (v4) UUID: a debug bundle's job id.
func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}
