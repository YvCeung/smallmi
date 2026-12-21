// Package script 内嵌数据库初始化脚本。
package script

import _ "embed"

//go:embed schema.sql
var Schema string

//go:embed agents.sql
var Agents string
