// Package webui содержит встроенную статику React SPA.
package webui

import "embed"

// FS — встроенная файловая система собранного фронтенда.
//
//go:embed all:dist
var FS embed.FS
