// Package all lists every engine. A new one enters here.
package all

import (
	"github.com/stanleygomes/sinai/internal/engine"
	"github.com/stanleygomes/sinai/internal/engine/mongodb"
	"github.com/stanleygomes/sinai/internal/engine/mysql"
	"github.com/stanleygomes/sinai/internal/engine/oracle"
	"github.com/stanleygomes/sinai/internal/engine/postgres"
	"github.com/stanleygomes/sinai/internal/engine/redis"
	"github.com/stanleygomes/sinai/internal/engine/sqlite"
	"github.com/stanleygomes/sinai/internal/engine/sqlserver"
)

// Engines gives one of each.
func Engines() []engine.Engine {
	return []engine.Engine{
		postgres.Engine{}, mysql.Engine{}, mysql.Engine{MariaDB: true}, sqlserver.Engine{},
		oracle.Engine{}, sqlite.Engine{}, mongodb.Engine{}, redis.Engine{},
	}
}
