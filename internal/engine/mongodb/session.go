package mongodb

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/stanleygomes/sinai/internal/domain"
	"github.com/stanleygomes/sinai/internal/engine"
)

type session struct {
	client *mongo.Client
	db     *mongo.Database
}

// Close does not wait for a server that is gone: the driver would look for it
// to say goodbye.
func (s *session) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	return s.client.Disconnect(ctx)
}

func (s *session) Read(ctx context.Context, statement string, sink domain.Sink) error {
	if err := engine.OnlyReads(classify(statement)); err != nil {
		return err
	}
	commands, err := parse(statement)
	if err != nil {
		return err
	}
	err = s.read(ctx, commands[0], sink)
	if errors.Is(err, domain.ErrEnough) {
		return nil
	}
	return failure(err)
}

func (s *session) read(ctx context.Context, c command, sink domain.Sink) error {
	filter, err := c.filter(0)
	if err != nil && c.method != "distinct" && c.method != "aggregate" {
		return err
	}
	coll := s.db.Collection(c.collection)
	switch c.method {
	case "getCollectionNames", "stats", "version":
		return s.about(ctx, c.method, sink)
	case "find", "findOne":
		return s.find(ctx, c, filter, sink)
	case "aggregate":
		pipeline := c.arg(0)
		if pipeline == nil {
			pipeline = bson.A{}
		}
		cursor, err := coll.Aggregate(ctx, pipeline)
		return pour(ctx, cursor, err, sink)
	case "getIndexes":
		cursor, err := coll.Indexes().List(ctx)
		return pour(ctx, cursor, err, sink)
	case "countDocuments", "count":
		n, err := coll.CountDocuments(ctx, filter)
		return single(sink, "count", n, err)
	case "estimatedDocumentCount":
		n, err := coll.EstimatedDocumentCount(ctx)
		return single(sink, "count", n, err)
	case "distinct":
		return s.distinct(ctx, c, sink)
	}
	return bad("%s does not read", c.method)
}

func (s *session) about(ctx context.Context, method string, sink domain.Sink) error {
	if method == "getCollectionNames" {
		objects, err := s.Objects(ctx)
		if err != nil {
			return err
		}
		if err := sink.Columns([]domain.Column{{Name: "collection"}}); err != nil {
			return err
		}
		for _, o := range objects {
			if err := sink.Row([]any{o.Name}); err != nil {
				return err
			}
		}
		return nil
	}
	name := map[string]string{"stats": "dbStats", "version": "buildInfo"}[method]
	raw, err := s.db.RunCommand(ctx, bson.D{{Key: name, Value: 1}}).Raw()
	if err != nil {
		return err
	}
	if err := sink.Columns(document); err != nil {
		return err
	}
	return sink.Row([]any{plain(raw)})
}

func (s *session) find(ctx context.Context, c command, filter any, sink domain.Sink) error {
	o := options.Find()
	if p := c.arg(1); p != nil {
		o.SetProjection(p)
	}
	if c.method == "findOne" {
		o.SetLimit(1)
	}
	for _, m := range c.modifiers {
		n, isNumber := m.arg(0).(int32)
		switch {
		case m.method == "sort":
			o.SetSort(m.arg(0))
		case m.method == "projection":
			o.SetProjection(m.arg(0))
		case m.method == "limit" && isNumber:
			o.SetLimit(int64(n))
		case m.method == "skip" && isNumber:
			o.SetSkip(int64(n))
		case m.method == "toArray" || m.method == "pretty":
		case m.method == "count":
			total, err := s.db.Collection(c.collection).CountDocuments(ctx, filter)
			return single(sink, "count", total, err)
		default:
			return bad("find() does not take .%s() here: use sort, projection, limit, skip or count", m.method)
		}
	}
	cursor, err := s.db.Collection(c.collection).Find(ctx, filter, o)
	return pour(ctx, cursor, err, sink)
}

func (s *session) distinct(ctx context.Context, c command, sink domain.Sink) error {
	field, ok := c.arg(0).(string)
	filter, err := c.filter(1)
	if !ok || err != nil {
		return bad(`use distinct("field", {filter})`)
	}
	result := s.db.Collection(c.collection).Distinct(ctx, field, filter)
	if result.Err() != nil {
		return result.Err()
	}
	var values []any
	if err := result.Decode(&values); err != nil {
		return err
	}
	if err := sink.Columns([]domain.Column{{Name: field}}); err != nil {
		return err
	}
	for _, v := range values {
		raw, err := bson.Marshal(bson.D{{Key: "v", Value: v}})
		if err != nil {
			return err
		}
		var holder map[string]json.RawMessage
		if err := json.Unmarshal(plain(raw), &holder); err != nil {
			return err
		}
		if err := sink.Row([]any{holder["v"]}); err != nil {
			return err
		}
	}
	return nil
}

var document = []domain.Column{{Name: "document", Type: "json"}}

// plain writes a document as relaxed Extended JSON.
func plain(raw bson.Raw) json.RawMessage {
	out, err := bson.MarshalExtJSON(raw, false, false)
	if err != nil {
		return json.RawMessage("null")
	}
	return out
}

func pour(ctx context.Context, cursor *mongo.Cursor, err error, sink domain.Sink) error {
	if err != nil {
		return err
	}
	defer func() { _ = cursor.Close(context.WithoutCancel(ctx)) }()
	if err := sink.Columns(document); err != nil {
		return err
	}
	for cursor.Next(ctx) {
		if err := sink.Row([]any{plain(cursor.Current)}); err != nil {
			return err
		}
	}
	return cursor.Err()
}

func single(sink domain.Sink, name string, value int64, err error) error {
	if err != nil {
		return err
	}
	if err := sink.Columns([]domain.Column{{Name: name}}); err != nil {
		return err
	}
	return sink.Row([]any{value})
}

// Objects lists the collections and views.
func (s *session) Objects(ctx context.Context) ([]domain.Object, error) {
	specs, err := s.db.ListCollectionSpecifications(ctx, bson.D{}, options.ListCollections().SetAuthorizedCollections(true).SetNameOnly(true))
	if err != nil {
		return nil, failure(err)
	}
	var out []domain.Object
	for _, spec := range specs {
		if !strings.HasPrefix(spec.Name, "system.") { // the server's own
			out = append(out, domain.Object{Name: spec.Name, Type: spec.Type})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

const sample = 100

// Describe reads the indexes, and the fields seen in a sample.
func (s *session) Describe(ctx context.Context, name string) (domain.Table, error) {
	objects, err := s.Objects(ctx)
	if err != nil {
		return domain.Table{}, err
	}
	at := slices.IndexFunc(objects, func(o domain.Object) bool { return o.Name == name })
	if at < 0 {
		return domain.Table{}, domain.Errorf(domain.NotFound, "no collection called %s", name)
	}
	t := domain.Table{Object: objects[at], Note: "fields seen in the first 100 documents"}
	cursor, err := s.db.Collection(name).Find(ctx, bson.D{}, options.Find().SetLimit(sample))
	if err != nil {
		return t, failure(err)
	}
	defer func() { _ = cursor.Close(context.WithoutCancel(ctx)) }()
	for cursor.Next(ctx) {
		elements, _ := cursor.Current.Elements()
		for _, e := range elements {
			if !slices.ContainsFunc(t.Columns, func(c domain.Column) bool { return c.Name == e.Key() }) {
				t.Columns = append(t.Columns, domain.Column{Name: e.Key(), Type: e.Value().Type.String(), Nullable: e.Key() != "_id", PrimaryKey: e.Key() == "_id"})
			}
		}
	}
	if err := cursor.Err(); err != nil || t.Type == "view" {
		return t, failure(err)
	}
	return s.indexes(ctx, t)
}

func (s *session) indexes(ctx context.Context, t domain.Table) (domain.Table, error) {
	specs, err := s.db.Collection(t.Name).Indexes().ListSpecifications(ctx)
	if err != nil {
		return t, failure(err)
	}
	for _, spec := range specs {
		index := domain.Index{Name: spec.Name, Unique: spec.Name == "_id_" || spec.Unique != nil && *spec.Unique}
		keys, _ := spec.KeysDocument.Elements()
		for _, k := range keys {
			index.Columns = append(index.Columns, k.Key())
		}
		t.Indexes = append(t.Indexes, index)
	}
	return t, nil
}

func (s *session) Everything(_ context.Context, name string) (string, error) {
	quoted, err := json.Marshal(name)
	return "db.getCollection(" + string(quoted) + ").find({})", err
}

// CanWrite looks for a writing action among the privileges of the login.
func (s *session) CanWrite(ctx context.Context) (bool, error) {
	var status struct {
		AuthInfo struct {
			Users      []bson.M `bson:"authenticatedUsers"`
			Privileges []struct {
				Actions []string `bson:"actions"`
			} `bson:"authenticatedUserPrivileges"`
		} `bson:"authInfo"`
	}
	err := s.db.RunCommand(ctx, bson.D{{Key: "connectionStatus", Value: 1}, {Key: "showPrivileges", Value: true}}).Decode(&status)
	if err != nil {
		return false, failure(err)
	}
	if len(status.AuthInfo.Users) == 0 {
		return true, nil // no login: the server lets anyone do anything
	}
	for _, p := range status.AuthInfo.Privileges {
		if slices.ContainsFunc(p.Actions, func(a string) bool { return a == "insert" || a == "update" || a == "remove" }) {
			return true, nil
		}
	}
	return false, nil
}
