package mongodb

import (
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/stanleygomes/sinai/internal/domain"
)

func TestClassify(t *testing.T) {
	for text, want := range map[string]domain.Class{
		"db.users.find({age: {$gt: 30}, 'n': \"a)b\"}).sort({name: -1}).limit(5);": domain.ClassRead,
		"db.getCollection('a-b').findOne()":                                        domain.ClassRead,
		"db['x y'].countDocuments({})":                                             domain.ClassRead,
		"db.system.users.find()":                                                   domain.ClassRead,
		"show collections":                                                         domain.ClassRead,
		"db.a.aggregate([{$match: {a: 1}}])":                                       domain.ClassRead,
		"db.a.find({s: '$where'})":                                                 domain.ClassRead,
		"db.a.insertOne({a: 1})":                                                   domain.ClassInsert,
		"db.a.updateMany({a: 1}, {$set: {b: 2}})":                                  domain.ClassChange,
		"db.a.updateMany({}, {$set: {b: 2}})":                                      domain.ClassDestructive,
		"db.a.deleteMany()":                                                        domain.ClassDestructive,
		"db.a.find({}); db.a.drop()":                                               domain.ClassDestructive,
		"db.a.createIndex({a: 1})":                                                 domain.ClassSchema,
		"db.a.aggregate([{$match: {}}, {$out: 'b'}])":                              domain.ClassUnknown,
		"db.a.aggregate([{$facet: {x: [{$merge: {into: 'b'}}]}}])":                 domain.ClassUnknown,
		"db.a.aggregate([{\"\\u0024out\": 'b'}])":                                  domain.ClassUnknown,
		"db.a.find({$where: 'sleep(1)'})":                                          domain.ClassUnknown,
		"db.a.find({}, {x: {$function: {body: 'x'}}})":                             domain.ClassUnknown,
		"db.runCommand({drop: 'a'})":                                               domain.ClassUnknown,
		"db.adminCommand({shutdown: 1})":                                           domain.ClassUnknown,
		"db.a.findOneAndDelete({})":                                                domain.ClassUnknown,
		"users.find()":                                                             domain.ClassForbidden,
		"db.users":                                                                 domain.ClassForbidden,
		"db.users.find({)":                                                         domain.ClassForbidden,
		"":                                                                         domain.ClassForbidden,
		"db.a.find({}) db.a.drop()":                                                domain.ClassForbidden,
	} {
		if got := domain.Worst(classify(text)); got.Class != want {
			t.Errorf("%q: got %s (%s), want %s", text, got.Class, got.Reason, want)
		}
	}
}

func TestValues(t *testing.T) {
	r := &reader{src: `{_id: ObjectId('65a1b2c3d4e5f60718293a4b'), n: NumberLong(5), at: ISODate("2024-01-02"), l: [1, 2.5, -3,], r: /^a\/b/i, e: {$oid: "65a1b2c3d4e5f60718293a4b"}, d: NumberDecimal("1.10"), t: true, z: null}`}
	v, err := r.value(0)
	if err != nil {
		t.Fatal(err)
	}
	got, err := bson.MarshalExtJSON(v, false, false)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"_id":{"$oid":"65a1b2c3d4e5f60718293a4b"},"n":5,"at":{"$date":"2024-01-02T00:00:00Z"},"l":[1,2.5,-3],"r":{"$regularExpression":{"pattern":"^a\\/b","options":"i"}},"e":{"$oid":"65a1b2c3d4e5f60718293a4b"},"d":{"$numberDecimal":"1.10"},"t":true,"z":null}`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func FuzzParse(f *testing.F) {
	f.Add("db.a.find({a: 1})")
	f.Add(`db["x"].f('\u00e9', /a/)`)
	f.Fuzz(func(_ *testing.T, s string) { classify(s) })
}
