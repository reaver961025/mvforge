// Command mvforge-gui is the graphical interface of mvforge.
//
// It serves the Svelte frontend and the JSON/SSE API on a loopback listener.
// Two window hosts share the exact same code and UI:
//
//   - default (browser mode): opens the system browser at the local URL —
//     pure Go, no CGO, works everywhere;
//   - wails (build tag `wails`, `go build -tags wails`): a native Wails v3
//     webview window pointing at the same loopback URL.
package main

import (
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"

	"github.com/reaver961025/mvforge/internal/guiapi"
)

func main() {
	api := guiapi.New()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fmt.Fprintln(os.Stderr, "mvforge-gui: no se pudo abrir el puerto local:", err)
		os.Exit(1)
	}
	url := "http://" + ln.Addr().String()

	mux := http.NewServeMux()
	mux.Handle("/api/", api.Handler())
	sub, _ := fs.Sub(frontendFS, "frontend/dist")
	mux.Handle("/", http.FileServer(http.FS(sub)))

	go func() {
		if err := http.Serve(ln, mux); err != nil {
			fmt.Fprintln(os.Stderr, "mvforge-gui: servidor:", err)
			os.Exit(1)
		}
	}()

	fmt.Printf("mvforge GUI en %s\n", url)
	runWindow(url)
}
