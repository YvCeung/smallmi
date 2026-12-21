// Package script 内嵌数据库初始化脚本。
package script

import _ "embed"

//go:embed prepare_uuid.sql
var PrepareUUID string

//go:embed migrate_uuid.sql
var MigrateUUID string

//go:embed schema.sql
var Schema string

//go:embed agents.sql
var Agents string
