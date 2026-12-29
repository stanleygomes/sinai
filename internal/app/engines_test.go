package app

import (
	"errors"
	"strings"
	"testing"

	"github.com/stanleygomes/sinai/internal/domain"
	"github.com/stanleygomes/sinai/internal/engine"
)

func TestCleanerHidesTheAddress(t *testing.T) {
	clean := cleaner(engine.Target{
		Connection: domain.Connection{Host: "db.internal", Database: "shop"}, User: "reader", Password: domain.NewSecret("s3cret-pw"),
	})
	err := clean(errors.New("connection(db.internal:27017[-18]) of reader with s3cret-pw: read tcp 10.1.2.3:56848->10.9.8.7:27017 [fe80::1%eth0]:27017: gone at 10:20:30, version 8.0.1.2"))
	for _, secret := range []string{"db.internal", "reader", "s3cret-pw", "10.1.2.3", "10.9.8.7", "fe80"} {
		if strings.Contains(err.Error(), secret) {
			t.Errorf("%q is in: %v", secret, err)
		}
	}
	if !strings.Contains(err.Error(), "gone at 10:20:30, version 8.0.1.2") {
		t.Errorf("it took too much: %v", err)
	}
}
