// An identity data transform for US-P111.7.1's stack test: each record goes
// to the output topic as it is. Built and deployed by setup.sh.
package main

import "github.com/redpanda-data/redpanda/src/transform-sdk/go/transform"

func main() {
	transform.OnRecordWritten(func(e transform.WriteEvent, w transform.RecordWriter) error {
		return w.Write(e.Record())
	})
}
