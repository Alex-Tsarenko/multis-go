// Command server — точка входа приложения multis-go.
package main

import (
	"flag"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"

	"multis-go/internal/api"
	"multis-go/internal/store"
	"multis-go/internal/webui"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "адрес прослушивания")
	dataDir := flag.String("data", "", "каталог данных (по умолчанию ~/.multis-go)")
	staticDir := flag.String("static", "", "каталог собранного SPA (по умолчанию — встроенный)")
	flag.Parse()

	dir := *dataDir
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			log.Fatalf("не удалось определить домашний каталог: %v", err)
		}
		dir = filepath.Join(home, ".multis-go")
	}

	st, err := store.New(dir)
	if err != nil {
		log.Fatalf("не удалось инициализировать хранилище: %v", err)
	}

	srv := api.NewServer(st, *staticDir)
	if *staticDir == "" {
		sub, err := fs.Sub(webui.FS, "dist")
		if err != nil {
			log.Fatalf("встроенная статика недоступна: %v", err)
		}
		srv.SetStaticFS(http.FS(sub))
	}

	log.Printf("multis-go: http://%s (данные: %s)", *addr, dir)
	log.Fatal(http.ListenAndServe(*addr, srv.Handler()))
}
