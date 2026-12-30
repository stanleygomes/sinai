package mongodb

import (
	"context"
	"errors"
	"slices"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/x/mongo/driver/topology"

	"github.com/stanleygomes/sinai/internal/domain"
	"github.com/stanleygomes/sinai/internal/engine"
)

// Write runs one statement, or several in a transaction (replica sets only).
// One that takes many documents also gets a transaction, where there is one:
// alone, the server would keep what it did before an error.
func (s *session) Write(ctx context.Context, statements []string, limit int) ([]domain.Result, error) {
	var commands []command
	for _, text := range statements {
		parsed, err := parse(text)
		if err != nil {
			return nil, err
		}
		commands = append(commands, parsed...)
	}
	if len(commands) != 1 {
		for _, c := range commands {
			if class, _ := c.classify(); class > domain.ClassChange && c.method != "updateMany" && c.method != "deleteMany" {
				return nil, bad("%s cannot be undone together with others: send it alone", c.method)
			}
		}
		results, err := s.together(ctx, commands, limit)
		return results, failure(err)
	}
	many := slices.Contains([]string{"insertMany", "updateMany", "deleteMany"}, commands[0].method)
	if many {
		results, err := s.together(ctx, commands, limit)
		var refused mongo.CommandError
		if !errors.As(err, &refused) || refused.Code != noTransactions {
			return results, failure(err)
		}
	}
	r, err := s.write(ctx, commands[0], limit)
	if err == nil {
		return []domain.Result{r}, nil
	}
	var nowhere topology.ServerSelectionError
	if errors.As(err, &nowhere) {
		return nil, failure(err) // it was not sent
	}
	err = failure(err)
	if many && domain.CodeOf(err) == domain.Database {
		return nil, domain.Errorf(domain.Database, "%s; this server has no transactions, so what it did before the error was saved", err.Error())
	}
	return nil, engine.Unconfirmed(err)
}

// noTransactions is the code of a server that is not a replica set.
const noTransactions = 20

// together runs the commands in one transaction.
func (s *session) together(ctx context.Context, commands []command, limit int) ([]domain.Result, error) {
	tx, err := s.client.StartSession()
	if err != nil {
		return nil, err
	}
	defer tx.EndSession(context.WithoutCancel(ctx))
	ran := false // all of them, so what is left is the commit
	out, err := tx.WithTransaction(ctx, func(ctx context.Context) (any, error) {
		ran = false
		var results []domain.Result
		for _, c := range commands {
			r, err := s.write(ctx, c, limit)
			if err != nil {
				return nil, err
			}
			results = append(results, r)
		}
		ran = true
		return results, nil
	})
	if err != nil && ran {
		return nil, engine.Unconfirmed(failure(err))
	}
	results, _ := out.([]domain.Result)
	return results, err
}

func affected(n int64, err error) (domain.Result, error) {
	if err != nil {
		return domain.Result{}, err
	}
	return domain.Result{Affected: &n}, nil
}

func (s *session) write(ctx context.Context, c command, limit int) (domain.Result, error) {
	if class, why := c.classify(); class == domain.ClassRead || reads[c.method] {
		keep := &engine.Keeper{Limit: limit}
		err := s.read(ctx, c, keep)
		return domain.Result{Rows: &keep.Rows}, err
	} else if class == domain.ClassUnknown {
		return domain.Result{}, bad("%s", why)
	}
	coll := s.db.Collection(c.collection)
	switch c.method {
	case "insertOne", "insertMany":
		return insert(ctx, coll, c)
	case "updateOne", "updateMany", "replaceOne":
		return update(ctx, coll, c)
	case "deleteOne", "deleteMany":
		return remove(ctx, coll, c)
	}
	return domain.Result{}, s.structure(ctx, coll, c)
}

func insert(ctx context.Context, coll *mongo.Collection, c command) (domain.Result, error) {
	if c.method == "insertOne" {
		_, err := coll.InsertOne(ctx, c.arg(0))
		return affected(1, err)
	}
	documents, ok := c.arg(0).(bson.A)
	if !ok {
		return domain.Result{}, bad("insertMany takes a list of documents")
	}
	done, err := coll.InsertMany(ctx, documents)
	if err != nil {
		return domain.Result{}, err
	}
	return affected(int64(len(done.InsertedIDs)), nil)
}

func update(ctx context.Context, coll *mongo.Collection, c command) (domain.Result, error) {
	filter, err := c.filter(0)
	if err != nil {
		return domain.Result{}, err
	}
	upsert := false
	if o, ok := c.arg(2).(bson.D); ok {
		for _, e := range o {
			if on, isBool := e.Value.(bool); e.Key == "upsert" && isBool {
				upsert = on
				continue
			}
			return domain.Result{}, bad("%s takes only the option upsert", c.method)
		}
	}
	var done *mongo.UpdateResult
	switch c.method {
	case "updateOne":
		done, err = coll.UpdateOne(ctx, filter, c.arg(1), options.UpdateOne().SetUpsert(upsert))
	case "updateMany":
		done, err = coll.UpdateMany(ctx, filter, c.arg(1), options.UpdateMany().SetUpsert(upsert))
	default:
		done, err = coll.ReplaceOne(ctx, filter, c.arg(1), options.Replace().SetUpsert(upsert))
	}
	if err != nil {
		return domain.Result{}, err
	}
	return affected(done.ModifiedCount+done.UpsertedCount, nil)
}

func remove(ctx context.Context, coll *mongo.Collection, c command) (domain.Result, error) {
	filter, err := c.filter(0)
	if err != nil {
		return domain.Result{}, err
	}
	var done *mongo.DeleteResult
	if c.method == "deleteOne" {
		done, err = coll.DeleteOne(ctx, filter)
	} else {
		done, err = coll.DeleteMany(ctx, filter)
	}
	if err != nil {
		return domain.Result{}, err
	}
	return affected(done.DeletedCount, nil)
}

func (s *session) structure(ctx context.Context, coll *mongo.Collection, c command) error {
	name, isText := c.arg(0).(string)
	switch {
	case c.method == "createCollection" && isText:
		return s.db.CreateCollection(ctx, name)
	case c.method == "dropDatabase":
		return s.db.Drop(ctx)
	case c.method == "drop":
		return coll.Drop(ctx)
	case c.method == "dropIndex" && isText:
		return coll.Indexes().DropOne(ctx, name)
	case c.method == "renameCollection" && isText:
		return s.client.Database("admin").RunCommand(ctx, bson.D{
			{Key: "renameCollection", Value: s.db.Name() + "." + c.collection}, {Key: "to", Value: s.db.Name() + "." + name},
		}).Err()
	case c.method == "createIndex":
		o := options.Index()
		if given, ok := c.arg(1).(bson.D); ok {
			for _, e := range given {
				on, _ := e.Value.(bool)
				text, _ := e.Value.(string)
				switch e.Key {
				case "unique":
					o.SetUnique(on)
				case "name":
					o.SetName(text)
				default:
					return bad("createIndex takes only the options unique and name")
				}
			}
		}
		_, err := coll.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: c.arg(0), Options: o})
		return err
	}
	return bad("%s: invalid arguments", c.method)
}
