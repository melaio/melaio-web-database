package brokerc

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
)

// US-P111.1.1/AC2: when no broker answers about groups (a coordinator out of
// reach), Groups ends after groupTimeout with the message that says so.
func TestGroupsTimeOut(t *testing.T) {
	if testing.Short() {
		t.Skip("waits groupTimeout (20 s)")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var held []net.Conn
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			held = append(held, c) // accepted, never answered
			mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		ln.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, c := range held {
			c.Close()
		}
	})
	cl, err := kgo.NewClient(kgo.SeedBrokers(ln.Addr().String()))
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	k := &KafkaConn{cl: cl, adm: kadm.NewClient(cl)}

	start := time.Now()
	_, err = k.Groups(context.Background())
	took := time.Since(start)
	const want = "the brokers didn't answer about consumer groups in 20s"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("err = %v, want %q", err, want)
	}
	if took > 21*time.Second {
		t.Fatalf("took %s, want at most 21 s", took)
	}
	t.Logf("answered in %s", took.Round(time.Millisecond))
}

func hexSHA(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func hmacSHA(key []byte, s string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(s))
	return m.Sum(nil)
}

// sigv4Key is AWS Signature Version 4's signing key.
func sigv4Key(secret, date, region, service string) []byte {
	k := hmacSHA([]byte("AWS4"+secret), date)
	k = hmacSHA(k, region)
	k = hmacSHA(k, service)
	return hmacSHA(k, "aws4_request")
}

// sigv4 signs a canonical request the way AWS's documentation spells it out.
func sigv4(secret, stamp, region, service, canonical string) string {
	date := stamp[:8]
	scope := date + "/" + region + "/" + service + "/aws4_request"
	toSign := "AWS4-HMAC-SHA256\n" + stamp + "\n" + scope + "\n" + hexSHA(canonical)
	return hex.EncodeToString(hmacSHA(sigv4Key(secret, date, region, service), toSign))
}

const awsExampleSecret = "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY"

// US-P111.1.1/AC5: AWS_MSK_IAM signs its login the way AWS says. sigv4 is
// first checked against AWS's own example (the IAM ListUsers request of the
// Signature Version 4 documentation), then recomputes the signature of the
// payload melaio sends: it must be the same.
func TestMSKIAMSignsLikeAWS(t *testing.T) {
	example := "GET\n/\nAction=ListUsers&Version=2010-05-08\n" +
		"content-type:application/x-www-form-urlencoded; charset=utf-8\nhost:iam.amazonaws.com\nx-amz-date:20150830T123600Z\n\n" +
		"content-type;host;x-amz-date\n" + hexSHA("")
	if got := hexSHA(example); got != "f536975d06c0309214f805bb90ccff089219ecd68b2577efef23edd43b7e1a59" {
		t.Fatalf("AWS example: canonical request hash %s", got)
	}
	if got := hex.EncodeToString(sigv4Key(awsExampleSecret, "20150830", "us-east-1", "iam")); got != "c4afb1cc5771d871763a393e44b703571b55cc28424d1a5e86da6ed3c154a4b9" {
		t.Fatalf("AWS example: signing key %s", got)
	}
	if got := sigv4(awsExampleSecret, "20150830T123600Z", "us-east-1", "iam", example); got != "5d672d79c15b13162d9279b0855cfba6789a8edb4c82c400e06b5924a6f2b5d7" {
		t.Fatalf("AWS example: signature %s", got)
	}

	const host = "b-1.demo.ab12cd.c2.kafka.us-east-1.amazonaws.com"
	const session = "session/token+with=signs"
	mech, err := kafkaSASL(Spec{User: "AKIDEXAMPLE", Password: awsExampleSecret}, url.Values{"sasl": {"aws_msk_iam"}, "aws.session": {session}})
	if err != nil {
		t.Fatal(err)
	}
	if mech.Name() != "AWS_MSK_IAM" {
		t.Fatalf("mechanism %s", mech.Name())
	}
	_, first, err := mech.Authenticate(context.Background(), host+":9098")
	if err != nil {
		t.Fatal(err)
	}
	var p map[string]string
	if err := json.Unmarshal(first, &p); err != nil {
		t.Fatalf("payload %s: %v", first, err)
	}
	stamp := p["x-amz-date"]
	if len(stamp) != len("20060102T150405Z") {
		t.Fatalf("x-amz-date %q", stamp)
	}
	for k, want := range map[string]string{
		"version": "2020_10_22", "host": host, "action": "kafka-cluster:Connect", "user-agent": "melaio",
		"x-amz-algorithm":      "AWS4-HMAC-SHA256",
		"x-amz-credential":     "AKIDEXAMPLE/" + stamp[:8] + "/us-east-1/kafka-cluster/aws4_request",
		"x-amz-signedheaders":  "host",
		"x-amz-security-token": session,
	} {
		if p[k] != want {
			t.Errorf("%s = %q, want %q", k, p[k], want)
		}
	}
	// AWS's canonical query: names sorted, values URI-encoded (%20, never +).
	query := url.Values{
		"Action":               {p["action"]},
		"X-Amz-Algorithm":      {p["x-amz-algorithm"]},
		"X-Amz-Credential":     {p["x-amz-credential"]},
		"X-Amz-Date":           {stamp},
		"X-Amz-Expires":        {p["x-amz-expires"]},
		"X-Amz-Security-Token": {p["x-amz-security-token"]},
		"X-Amz-SignedHeaders":  {p["x-amz-signedheaders"]},
	}
	canonical := "GET\n/\n" + strings.ReplaceAll(query.Encode(), "+", "%20") + "\nhost:" + host + "\n\nhost\n" + hexSHA("")
	if want := sigv4(awsExampleSecret, stamp, "us-east-1", "kafka-cluster", canonical); p["x-amz-signature"] != want {
		t.Fatalf("x-amz-signature %s, want %s", p["x-amz-signature"], want)
	}
}

// US-P111.1.1/AC5: OAUTHBEARER sends the static token (the password).
func TestOAuthBearerSendsTheToken(t *testing.T) {
	if _, err := kafkaSASL(Spec{}, url.Values{"sasl": {"oauthbearer"}}); err == nil {
		t.Fatal("no token, no error")
	}
	mech, err := kafkaSASL(Spec{Password: "tok-123"}, url.Values{"sasl": {"OAUTHBEARER"}})
	if err != nil {
		t.Fatal(err)
	}
	if mech.Name() != "OAUTHBEARER" {
		t.Fatalf("mechanism %s", mech.Name())
	}
	_, first, err := mech.Authenticate(context.Background(), "localhost:19094")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(first), "auth=Bearer tok-123") {
		t.Fatalf("first message %q", first)
	}
}
