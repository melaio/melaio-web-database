package brokerc

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// Security (US-P111.6.1, SCR-KAFKA-SECURITY): a cluster's ACLs, SCRAM users
// and client quotas, in Kafka's own words (kafka-acls.sh, kafka-configs.sh).
// A password goes to the broker and nowhere else: no listing, error or
// String carries one (NFR-P111.4).

// errNoAuthorizer: the cluster answered SECURITY_DISABLED.
var errNoAuthorizer = errors.New("this cluster has no authorizer (authorizer.class.name isn't set): it doesn't check ACLs and keeps none")

// ---------- ACLs ----------

// ACL is one access control entry. ResourceType: TOPIC, GROUP, CLUSTER,
// TRANSACTIONAL_ID or DELEGATION_TOKEN; Pattern: LITERAL or PREFIXED;
// Principal: Type:name (User:alice); Host: an IP or *; Operation: ALL, READ,
// WRITE, CREATE, DELETE, ALTER, DESCRIBE, CLUSTER_ACTION, DESCRIBE_CONFIGS,
// ALTER_CONFIGS, IDEMPOTENT_WRITE, CREATE_TOKENS or DESCRIBE_TOKENS;
// Permission: ALLOW or DENY. Any case is taken in.
type ACL struct {
	ResourceType string `json:"resourceType"`
	ResourceName string `json:"resourceName"`
	Pattern      string `json:"pattern"`
	Principal    string `json:"principal"`
	Host         string `json:"host"`
	Operation    string `json:"operation"`
	Permission   string `json:"permission"`
}

// ACLFilter narrows the list: Principal and Resource match a part of the
// principal or of the resource's name, any case; ResourceType and Operation
// match exactly. Empty: any.
type ACLFilter struct {
	Principal    string `json:"principal,omitempty"`
	ResourceType string `json:"resourceType,omitempty"`
	Resource     string `json:"resource,omitempty"`
	Operation    string `json:"operation,omitempty"`
}

// ACLList is the ACLs; Enabled is false when the cluster has no authorizer.
type ACLList struct {
	Enabled bool  `json:"enabled"`
	ACLs    []ACL `json:"acls"`
}

func msgOf(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// normEnum is an enum's name without case, dashes, underscores or dots.
func normEnum(s string) string {
	return strings.ToLower(strings.NewReplacer("-", "", "_", "", ".", "", " ", "").Replace(s))
}

// aclWire is an ACL in the protocol's enums.
type aclWire struct {
	rt              kmsg.ACLResourceType
	name            string
	pt              kmsg.ACLResourcePatternType
	principal, host string
	op              kmsg.ACLOperation
	perm            kmsg.ACLPermissionType
}

// wire checks a and puts it in the protocol's enums: a bare principal is a
// User, no host is every host, the cluster resource is kafka-cluster.
func (a ACL) wire() (aclWire, error) {
	var w aclWire
	var err error
	if w.rt, err = kmsg.ParseACLResourceType(a.ResourceType); err != nil || w.rt < kmsg.ACLResourceTypeTopic || w.rt > kmsg.ACLResourceTypeDelegationToken {
		return w, fmt.Errorf("resource type %q: TOPIC, GROUP, CLUSTER, TRANSACTIONAL_ID or DELEGATION_TOKEN", a.ResourceType)
	}
	w.name = strings.TrimSpace(a.ResourceName)
	if w.rt == kmsg.ACLResourceTypeCluster {
		w.name = "kafka-cluster" // the only cluster resource
	}
	if w.name == "" {
		return w, errors.New("name the resource (* is every one)")
	}
	w.pt = kmsg.ACLResourcePatternTypeLiteral
	if a.Pattern != "" {
		if w.pt, err = kmsg.ParseACLResourcePatternType(a.Pattern); err != nil || (w.pt != kmsg.ACLResourcePatternTypeLiteral && w.pt != kmsg.ACLResourcePatternTypePrefixed) {
			return w, fmt.Errorf("pattern %q: LITERAL or PREFIXED", a.Pattern)
		}
	}
	if w.principal = strings.TrimSpace(a.Principal); w.principal == "" {
		return w, errors.New("name the principal, e.g. User:alice")
	}
	if !strings.Contains(w.principal, ":") {
		w.principal = "User:" + w.principal
	}
	if w.host = strings.TrimSpace(a.Host); w.host == "" {
		w.host = "*"
	}
	if w.op, err = kmsg.ParseACLOperation(a.Operation); err != nil || w.op <= kmsg.ACLOperationAny {
		return w, fmt.Errorf("operation %q: ALL, READ, WRITE, CREATE, DELETE, ALTER, DESCRIBE, CLUSTER_ACTION, DESCRIBE_CONFIGS, ALTER_CONFIGS, IDEMPOTENT_WRITE, CREATE_TOKENS or DESCRIBE_TOKENS", a.Operation)
	}
	if w.perm, err = kmsg.ParseACLPermissionType(a.Permission); err != nil || (w.perm != kmsg.ACLPermissionTypeAllow && w.perm != kmsg.ACLPermissionTypeDeny) {
		return w, fmt.Errorf("permission %q: ALLOW or DENY", a.Permission)
	}
	return w, nil
}

func (a ACL) key() string {
	return strings.Join([]string{a.ResourceType, a.ResourceName, a.Pattern, a.Principal, a.Host, a.Operation, a.Permission}, "|")
}

func aclErr(err error, msg *string) error {
	if errors.Is(err, kerr.SecurityDisabled) {
		return errNoAuthorizer
	}
	return withMessage(err, msgOf(msg))
}

// describeACLs is every ACL on resources of type rt (Any: all of them).
func (k *KafkaConn) describeACLs(ctx context.Context, rt kmsg.ACLResourceType) (ACLList, error) {
	pctx, cancel := context.WithTimeout(ctx, adminTimeout)
	defer cancel()
	req := kmsg.NewPtrDescribeACLsRequest()
	req.ResourceType = rt
	req.ResourcePatternType = kmsg.ACLResourcePatternTypeAny
	req.Operation = kmsg.ACLOperationAny
	req.PermissionType = kmsg.ACLPermissionTypeAny
	resp, err := req.RequestWith(pctx, k.cl)
	if err != nil {
		return ACLList{}, adminErr(ctx, pctx, err, "ACLs")
	}
	if err := kerr.ErrorForCode(resp.ErrorCode); err != nil {
		if errors.Is(err, kerr.SecurityDisabled) {
			return ACLList{ACLs: []ACL{}}, nil
		}
		return ACLList{}, aclErr(err, resp.ErrorMessage)
	}
	out := ACLList{Enabled: true, ACLs: []ACL{}}
	for _, r := range resp.Resources {
		for _, a := range r.ACLs {
			out.ACLs = append(out.ACLs, ACL{
				ResourceType: r.ResourceType.String(), ResourceName: r.ResourceName, Pattern: r.ResourcePatternType.String(),
				Principal: a.Principal, Host: a.Host, Operation: a.Operation.String(), Permission: a.PermissionType.String(),
			})
		}
	}
	sort.SliceStable(out.ACLs, func(i, j int) bool { return out.ACLs[i].key() < out.ACLs[j].key() })
	return out, nil
}

// ACLs is the cluster's ACLs that match f (AC1).
func (k *KafkaConn) ACLs(ctx context.Context, f ACLFilter) (ACLList, error) {
	l, err := k.describeACLs(ctx, kmsg.ACLResourceTypeAny)
	if err != nil || !l.Enabled {
		return l, err
	}
	p, r := strings.ToLower(strings.TrimSpace(f.Principal)), strings.ToLower(strings.TrimSpace(f.Resource))
	keep := []ACL{}
	for _, a := range l.ACLs {
		switch {
		case p != "" && !strings.Contains(strings.ToLower(a.Principal), p),
			r != "" && !strings.Contains(strings.ToLower(a.ResourceName), r),
			f.ResourceType != "" && normEnum(a.ResourceType) != normEnum(f.ResourceType),
			f.Operation != "" && normEnum(a.Operation) != normEnum(f.Operation):
			continue
		}
		keep = append(keep, a)
	}
	l.ACLs = keep
	return l, nil
}

// TopicACLs is the ACLs that reach a topic (AC4): literal on its name or *,
// prefixed on a start of its name.
func (k *KafkaConn) TopicACLs(ctx context.Context, topic string) (ACLList, error) {
	l, err := k.describeACLs(ctx, kmsg.ACLResourceTypeTopic)
	if err != nil || !l.Enabled {
		return l, err
	}
	literal, prefixed := kmsg.ACLResourcePatternTypeLiteral.String(), kmsg.ACLResourcePatternTypePrefixed.String()
	keep := []ACL{}
	for _, a := range l.ACLs {
		if (a.Pattern == literal && (a.ResourceName == topic || a.ResourceName == "*")) ||
			(a.Pattern == prefixed && strings.HasPrefix(topic, a.ResourceName)) {
			keep = append(keep, a)
		}
	}
	l.ACLs = keep
	return l, nil
}

// CreateACL adds one ACL.
func (k *KafkaConn) CreateACL(ctx context.Context, a ACL) error {
	w, err := a.wire()
	if err != nil {
		return err
	}
	pctx, cancel := context.WithTimeout(ctx, adminTimeout)
	defer cancel()
	req := kmsg.NewPtrCreateACLsRequest()
	c := kmsg.NewCreateACLsRequestCreation()
	c.ResourceType, c.ResourceName, c.ResourcePatternType = w.rt, w.name, w.pt
	c.Principal, c.Host, c.Operation, c.PermissionType = w.principal, w.host, w.op, w.perm
	req.Creations = append(req.Creations, c)
	resp, err := req.RequestWith(pctx, k.cl)
	if err != nil {
		return adminErr(ctx, pctx, err, "ACLs")
	}
	for _, r := range resp.Results {
		if err := kerr.ErrorForCode(r.ErrorCode); err != nil {
			return aclErr(err, r.ErrorMessage)
		}
	}
	return nil
}

// DeleteACL deletes exactly the ACL a, as the list shows it.
func (k *KafkaConn) DeleteACL(ctx context.Context, a ACL) error {
	w, err := a.wire()
	if err != nil {
		return err
	}
	pctx, cancel := context.WithTimeout(ctx, adminTimeout)
	defer cancel()
	req := kmsg.NewPtrDeleteACLsRequest()
	f := kmsg.NewDeleteACLsRequestFilter()
	f.ResourceType, f.ResourceName, f.ResourcePatternType = w.rt, &w.name, w.pt
	f.Principal, f.Host, f.Operation, f.PermissionType = &w.principal, &w.host, w.op, w.perm
	req.Filters = append(req.Filters, f)
	resp, err := req.RequestWith(pctx, k.cl)
	if err != nil {
		return adminErr(ctx, pctx, err, "ACLs")
	}
	n := 0
	for _, r := range resp.Results {
		if err := kerr.ErrorForCode(r.ErrorCode); err != nil {
			return aclErr(err, r.ErrorMessage)
		}
		for _, m := range r.MatchingACLs {
			if err := kerr.ErrorForCode(m.ErrorCode); err != nil {
				return aclErr(err, m.ErrorMessage)
			}
			n++
		}
	}
	if n == 0 {
		return errors.New("no such ACL: it may be deleted already")
	}
	return nil
}

// ---------- SCRAM users ----------

// ScramCred is a mechanism a user has a password for.
type ScramCred struct {
	Mechanism  string `json:"mechanism"`
	Iterations int32  `json:"iterations"`
}

// ScramUser is a user with SCRAM passwords; never the passwords themselves.
type ScramUser struct {
	User       string      `json:"user"`
	Mechanisms []ScramCred `json:"mechanisms"`
}

// ScramReq creates a user or changes a password. Create refuses a user that
// already has a password for Mechanism. Iterations: 4096 (0) to 16384.
type ScramReq struct {
	User       string `json:"user"`
	Mechanism  string `json:"mechanism"`
	Password   string `json:"password"`
	Iterations int32  `json:"iterations,omitempty"`
	Create     bool   `json:"create,omitempty"`
}

// String is the request without its password, for any log that prints it (AC2).
func (r ScramReq) String() string { return r.User + " " + r.Mechanism }

func scramMech(s string) (kadm.ScramMechanism, error) {
	switch normEnum(s) {
	case "scramsha256", "sha256":
		return kadm.ScramSha256, nil
	case "scramsha512", "sha512":
		return kadm.ScramSha512, nil
	}
	return 0, fmt.Errorf("mechanism %q: SCRAM-SHA-256 or SCRAM-SHA-512", s)
}

// scramMechs is the mechanisms user has a password for (none: not a user).
func (k *KafkaConn) scramMechs(ctx context.Context, user string) ([]kadm.ScramMechanism, error) {
	ds, err := k.adm.DescribeUserSCRAMs(ctx, user)
	if err != nil {
		return nil, err
	}
	d, ok := ds[user]
	if !ok || d.Err != nil { // RESOURCE_NOT_FOUND: no password yet
		return nil, nil
	}
	var ms []kadm.ScramMechanism
	for _, c := range d.CredInfos {
		ms = append(ms, c.Mechanism)
	}
	return ms, nil
}

// ScramUsers is the users with a SCRAM password, by name (AC2).
func (k *KafkaConn) ScramUsers(ctx context.Context) ([]ScramUser, error) {
	pctx, cancel := context.WithTimeout(ctx, adminTimeout)
	defer cancel()
	ds, err := k.adm.DescribeUserSCRAMs(pctx)
	if err != nil {
		return nil, adminErr(ctx, pctx, err, "SCRAM users")
	}
	out := []ScramUser{}
	for _, d := range ds.Sorted() {
		if d.Err != nil {
			continue
		}
		u := ScramUser{User: d.User, Mechanisms: []ScramCred{}}
		for _, c := range d.CredInfos {
			u.Mechanisms = append(u.Mechanisms, ScramCred{Mechanism: c.Mechanism.String(), Iterations: c.Iterations})
		}
		out = append(out, u)
	}
	return out, nil
}

// SaveScramUser creates a user (r.Create) or changes its password.
func (k *KafkaConn) SaveScramUser(ctx context.Context, r ScramReq) error {
	user := strings.TrimSpace(r.User)
	if user == "" {
		return errors.New("name the user")
	}
	m, err := scramMech(r.Mechanism)
	if err != nil {
		return err
	}
	if r.Password == "" {
		return errors.New("give the password")
	}
	it := r.Iterations
	if it == 0 {
		it = 4096
	}
	if it < 4096 || it > 16384 {
		return fmt.Errorf("iterations %d: 4096 to 16384", it)
	}
	pctx, cancel := context.WithTimeout(ctx, adminTimeout)
	defer cancel()
	if r.Create {
		ms, err := k.scramMechs(pctx, user)
		if err != nil {
			return adminErr(ctx, pctx, err, "SCRAM users")
		}
		if slices.Contains(ms, m) {
			return fmt.Errorf("%s already has a %s password: change it instead", user, m)
		}
	}
	rs, err := k.adm.AlterUserSCRAMs(pctx, nil, []kadm.UpsertSCRAM{{User: user, Mechanism: m, Iterations: it, Password: r.Password}})
	if err != nil {
		return adminErr(ctx, pctx, err, "SCRAM users")
	}
	for _, a := range rs {
		if a.Err != nil {
			return withMessage(a.Err, a.ErrMessage)
		}
	}
	return nil
}

// DeleteScramUser deletes user's password for mechanism, or every one of
// them (mechanism ""): a user with none left can't log in over SCRAM.
func (k *KafkaConn) DeleteScramUser(ctx context.Context, user, mechanism string) error {
	user = strings.TrimSpace(user)
	if user == "" {
		return errors.New("name the user")
	}
	pctx, cancel := context.WithTimeout(ctx, adminTimeout)
	defer cancel()
	var ms []kadm.ScramMechanism
	if mechanism != "" {
		m, err := scramMech(mechanism)
		if err != nil {
			return err
		}
		ms = []kadm.ScramMechanism{m}
	} else {
		var err error
		if ms, err = k.scramMechs(pctx, user); err != nil {
			return adminErr(ctx, pctx, err, "SCRAM users")
		}
		if len(ms) == 0 {
			return fmt.Errorf("%s has no SCRAM password", user)
		}
	}
	for _, m := range ms { // one per call: a user appears once in a request
		rs, err := k.adm.AlterUserSCRAMs(pctx, []kadm.DeleteSCRAM{{User: user, Mechanism: m}}, nil)
		if err != nil {
			return adminErr(ctx, pctx, err, "SCRAM users")
		}
		for _, a := range rs {
			if a.Err != nil {
				return withMessage(a.Err, a.ErrMessage)
			}
		}
	}
	return nil
}

// ---------- client quotas ----------

// QuotaKeys are the quotas the Security page sets (AC3).
var QuotaKeys = []string{"producer_byte_rate", "consumer_byte_rate", "request_percentage", "connection_creation_rate"}

// QuotaEntity is one part of whom a quota is for: Type user, client-id or
// ip; no Name is that type's default.
type QuotaEntity struct {
	Type string  `json:"type"`
	Name *string `json:"name,omitempty"`
}

// Quota is the quotas set for an entity.
type Quota struct {
	Entity []QuotaEntity       `json:"entity"`
	Values map[string]float64 `json:"values"`
}

// QuotaReq sets an entity's quotas; a nil value removes that quota.
type QuotaReq struct {
	Entity []QuotaEntity       `json:"entity"`
	Set    map[string]*float64 `json:"set"`
}

// entityLabel is an entity as kafka-configs.sh names it, its parts by type:
// user=alice, client-id=<default>.
func entityLabel(es []QuotaEntity) string {
	parts := make([]string, 0, len(es))
	for _, e := range es {
		n := "<default>"
		if e.Name != nil {
			n = *e.Name
		}
		parts = append(parts, e.Type+"="+n)
	}
	sort.Strings(parts)
	return strings.Join(parts, ", ")
}

func fromKadm(e kadm.ClientQuotaEntity) []QuotaEntity {
	out := make([]QuotaEntity, 0, len(e))
	for _, c := range e {
		out = append(out, QuotaEntity{Type: c.Type, Name: c.Name})
	}
	return out
}

// quotaEntity checks es: a user, a client-id, both, or an IP alone.
func quotaEntity(es []QuotaEntity) (kadm.ClientQuotaEntity, error) {
	if len(es) == 0 || len(es) > 2 {
		return nil, errors.New("a quota is for a user, a client-id, both, or an IP")
	}
	seen := map[string]bool{}
	var out kadm.ClientQuotaEntity
	for _, e := range es {
		t := strings.TrimSpace(e.Type)
		if t != "user" && t != "client-id" && t != "ip" {
			return nil, fmt.Errorf("entity type %q: user, client-id or ip", e.Type)
		}
		if seen[t] {
			return nil, fmt.Errorf("%s twice", t)
		}
		seen[t] = true
		var n *string
		if e.Name != nil {
			s := strings.TrimSpace(*e.Name)
			if s == "" {
				return nil, fmt.Errorf("name the %s, or take its default", t)
			}
			n = &s
		}
		out = append(out, kadm.ClientQuotaEntityComponent{Type: t, Name: n})
	}
	if seen["ip"] && len(out) > 1 {
		return nil, errors.New("an IP quota is for the IP alone")
	}
	return out, nil
}

// Quotas is every entity's quotas, by entity (AC3).
func (k *KafkaConn) Quotas(ctx context.Context) ([]Quota, error) {
	pctx, cancel := context.WithTimeout(ctx, adminTimeout)
	defer cancel()
	all, err := k.adm.DescribeClientQuotas(pctx, false, nil)
	if err != nil {
		return nil, adminErr(ctx, pctx, err, "client quotas")
	}
	// Some brokers leave IP quotas out of an empty filter: ask for them too.
	if ips, err := k.adm.DescribeClientQuotas(pctx, false, []kadm.DescribeClientQuotaComponent{{Type: "ip", MatchType: 2}}); err == nil {
		all = append(all, ips...)
	}
	seen := map[string]bool{}
	out := []Quota{}
	for _, q := range all {
		x := Quota{Entity: fromKadm(q.Entity), Values: map[string]float64{}}
		key := entityLabel(x.Entity)
		if seen[key] || len(q.Values) == 0 {
			continue
		}
		seen[key] = true
		for _, v := range q.Values {
			x.Values[v.Key] = v.Value
		}
		out = append(out, x)
	}
	sort.Slice(out, func(i, j int) bool { return entityLabel(out[i].Entity) < entityLabel(out[j].Entity) })
	return out, nil
}

// SetQuota creates or edits an entity's quotas.
func (k *KafkaConn) SetQuota(ctx context.Context, r QuotaReq) error {
	e, err := quotaEntity(r.Entity)
	if err != nil {
		return err
	}
	if len(r.Set) == 0 {
		return errors.New("set at least one quota")
	}
	var ops []kadm.AlterClientQuotaOp
	for _, key := range slices.Sorted(maps.Keys(r.Set)) {
		if !slices.Contains(QuotaKeys, key) {
			return fmt.Errorf("%q isn't a quota here: %s", key, strings.Join(QuotaKeys, ", "))
		}
		v := r.Set[key]
		if v == nil {
			ops = append(ops, kadm.AlterClientQuotaOp{Key: key, Remove: true})
			continue
		}
		if math.IsNaN(*v) || math.IsInf(*v, 0) || *v < 0 {
			return fmt.Errorf("%s: a number of 0 or more", key)
		}
		ops = append(ops, kadm.AlterClientQuotaOp{Key: key, Value: *v})
	}
	return k.alterQuota(ctx, e, ops)
}

// DeleteQuota removes every quota of an entity.
func (k *KafkaConn) DeleteQuota(ctx context.Context, entity []QuotaEntity) error {
	e, err := quotaEntity(entity)
	if err != nil {
		return err
	}
	qs, err := k.Quotas(ctx)
	if err != nil {
		return err
	}
	want := entityLabel(fromKadm(e))
	var ops []kadm.AlterClientQuotaOp
	for _, q := range qs {
		if entityLabel(q.Entity) == want {
			for _, key := range slices.Sorted(maps.Keys(q.Values)) {
				ops = append(ops, kadm.AlterClientQuotaOp{Key: key, Remove: true})
			}
		}
	}
	if len(ops) == 0 {
		return fmt.Errorf("no quota for %s", want)
	}
	return k.alterQuota(ctx, e, ops)
}

func (k *KafkaConn) alterQuota(ctx context.Context, e kadm.ClientQuotaEntity, ops []kadm.AlterClientQuotaOp) error {
	pctx, cancel := context.WithTimeout(ctx, adminTimeout)
	defer cancel()
	rs, err := k.adm.AlterClientQuotas(pctx, []kadm.AlterClientQuotaEntry{{Entity: e, Ops: ops}})
	if err != nil {
		return adminErr(ctx, pctx, err, "client quotas")
	}
	for _, r := range rs {
		if r.Err != nil {
			return withMessage(r.Err, r.ErrMessage)
		}
	}
	return nil
}
