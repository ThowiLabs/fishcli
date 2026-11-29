//go:build ignore

// build.go compila fishcli con la llave incrustada, sin tocar el codigo.
// No forma parte del paquete fishcli: se corre con go run build.go
// desde la carpeta del proyecto. La llave llega por --api-key o, si
// no se pasa, de FISH_AUDIO_TOKEN o FISHCLI_API_KEY del entorno.
// Nunca se imprime completa. Sin argumentos y sin llave en el entorno,
// o con argumentos invalidos, muestra la ayuda en vez de compilar.
// deuda-tecnica: los valores por defecto estan duplicados con main.go;
// mejorar solo si main.go los expone sin acoplar el build a su codigo.
package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"strings"
)

func maskKey(key string) string {
	if len(key) <= 4 {
		return "••••"
	}
	return "••••" + key[len(key)-4:]
}

func usage(w io.Writer) {
	fmt.Fprintln(w, "Compila fishcli con la llave de Fish Audio incrustada, sin tocar el codigo.")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Uso:")
	fmt.Fprintln(w, "  go run build.go [--api-key LLAVE] [--model MODELO] [--default-id-model ID]")
	fmt.Fprintln(w, "                  [--out RUTA] [--os SO] [--arch ARQUITECTURA]")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Banderas:")
	flag.PrintDefaults()
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Ejemplos:")
	fmt.Fprintln(w, "  go run build.go --api-key TU-LLAVE")
	fmt.Fprintln(w, "  FISH_AUDIO_TOKEN=TU-LLAVE go run build.go")
	fmt.Fprintln(w, "  go run build.go --default-id-model TU-ID --out dist/fishcli-amd64 --os linux --arch amd64")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "La llave tambien se toma de FISH_AUDIO_TOKEN o FISHCLI_API_KEY si no se pasa")
	fmt.Fprintln(w, "--api-key. Pasar la llave como bandera la deja en el historial del shell;")
	fmt.Fprintln(w, "el entorno es la forma recomendada. La llave nunca se imprime completa.")
}

func main() {
	log.SetFlags(0)
	flag.Usage = func() { usage(os.Stderr) }
	apiKey := flag.String("api-key", "", "Llave de Fish Audio a incrustar. Si se omite, se toma de FISH_AUDIO_TOKEN o FISHCLI_API_KEY.")
	model := flag.String("model", "s2.1-pro-free", "Modelo por defecto a incrustar.")
	voiceID := flag.String("default-id-model", "", "Id de voz por defecto a incrustar.")
	out := flag.String("out", "dist/fishcli", "Ruta del binario a generar.")
	goos := flag.String("os", "", "GOOS para compilacion cruzada (opcional).")
	goarch := flag.String("arch", "", "GOARCH para compilacion cruzada (opcional).")
	flag.Parse()

	if flag.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "argumento no reconocido: %s\n\n", strings.Join(flag.Args(), " "))
		usage(os.Stderr)
		os.Exit(2)
	}

	key := strings.TrimSpace(*apiKey)
	if key == "" {
		key = strings.TrimSpace(os.Getenv("FISH_AUDIO_TOKEN"))
	}
	if key == "" {
		key = strings.TrimSpace(os.Getenv("FISHCLI_API_KEY"))
	}
	if key == "" {
		if len(os.Args) == 1 {
			usage(os.Stdout)
			return
		}
		fmt.Fprintln(os.Stderr, "falta la llave: pasa --api-key o define FISH_AUDIO_TOKEN en el entorno")
		fmt.Fprintln(os.Stderr)
		usage(os.Stderr)
		os.Exit(2)
	}
	if _, err := os.Stat("main.go"); err != nil {
		log.Fatal("corre build.go desde la carpeta de fishcli (falta main.go)")
	}
	if err := os.MkdirAll("dist", 0o755); err != nil {
		log.Fatal(err)
	}

	ldflags := "-X main.embeddedAPIKey=" + key +
		" -X main.defaultModel=" + *model +
		" -X main.defaultReferenceID=" + *voiceID
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags", ldflags, "-o", *out, ".")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if *goos != "" {
		cmd.Env = append(cmd.Env, "GOOS="+*goos)
	}
	if *goarch != "" {
		cmd.Env = append(cmd.Env, "GOARCH="+*goarch)
	}
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		log.Fatalf("build fallo: %v", err)
	}
	fmt.Printf("built %s (model %s, voice %s, key %s)\n", *out, *model, *voiceID, maskKey(key))
}
