# fishcli

fishcli genera voz con Fish Audio desde la terminal. Lee un guion dividido en escenas o un solo texto, y escribe el audio en archivos.

Usa solo la librería estándar de Go. No necesita ffmpeg ni otras dependencias.

## Requisitos

Go 1.24 o superior, y una llave de la API de Fish Audio. La llave se consigue en el panel de Fish Audio.

## Compilar

`go build -o fishcli .`

Ese binario no trae llave. Para compilar con la llave incrustada, ver la sección La llave.

## La llave

fishcli busca la llave en orden y usa la primera que encuentra:

1. La variable de entorno FISH_AUDIO_API_KEY o FISH_AUDIO_TOKEN.
2. Un archivo indicado con --env-file, con una línea FISH_AUDIO_API_KEY=... o FISH_AUDIO_TOKEN=...
3. La llave incrustada al compilar.

**La llave nunca queda guardada en el código.** Tampoco se imprime completa. El comando doctor solo muestra los últimos cuatro caracteres.

Para incrustarla sin tocar el código, desde la carpeta del proyecto:

`go run build.go --api-key TU-LLAVE`

build.go acepta además --model, --default-id-model, --out, --os y --arch. Si no se pasa --api-key, toma la llave de FISH_AUDIO_TOKEN o FISHCLI_API_KEY. Sin argumentos y sin llave en el entorno, muestra la ayuda en vez de compilar. El Makefile ofrece lo mismo con `make build-embedded` y FISHCLI_API_KEY en el entorno.

Pasar la llave como bandera la deja en el historial del shell. El entorno es la forma recomendada.

## Comandos

`fishcli generate` lee storyboard.json y genera un archivo por escena en la carpeta audio. Salta las escenas cuyo texto, modelo, voz o formato no cambió, y al terminar escribe el marcador FISH_COMPLETE. Acepta --storyboard, --audio-dir, --force, --only y --json. Con --mix mezcla las escenas al terminar.

`fishcli tts --text "Hola" --out voz.mp3` genera voz para un solo texto. Acepta --text-file, --reference-id, --model, --language y --format. El formato por defecto es mp3.

`fishcli mix` mezcla los archivos wav que ya existen en audio, sin llamar a la API y sin necesitar llave. Escribe el archivo mezclado y timeline.json.

`fishcli voices` lista las voces de la cuenta, con la voz por defecto primero y marcada. Acepta --search, --json y --all para incluir voces públicas.

`fishcli doctor` revisa que haya llave y que el storyboard, si existe, sea válido. No genera audio ni llama a la API.

`fishcli version` muestra la versión, el modelo y la voz por defecto.

## Storyboard

```json
{
  "reference_id": "TU-REFERENCE-ID",
  "language": "es-MX",
  "format": "wav",
  "scenes": [
    {"key": "escena-01", "voice": "Hola, esto se pronuncia tal cual..."},
    {"key": "escena-02", "voice": "Segunda escena..."}
  ]
}
```

También se aceptan `model` en vez de `tts_engine`, `escenas` en vez de `scenes`, y `text` en vez de `voice` en cada escena. Una escena puede llevar su propio `reference_id` o `model`. La clave de cada escena solo admite letras, dígitos, punto, guion y guion bajo, porque se usa como nombre de archivo.

El texto se envía tal cual está escrito. La petición desactiva la normalización, así que el texto fonético se pronuncia como está.

## Mezcla y timeline

Cada escena dura su voz más 0.4 segundos de pausa, y la última suma 1.0 segundo. La mezcla solo acepta wav con el mismo sample rate y los mismos canales, porque Go sin dependencias no decodifica mp3. timeline.json registra por escena la clave, el archivo, el inicio, la duración con pausa y la duración de la voz sola, además del total y un mapa de duraciones por clave.

```json
{
  "totalDuration": 4.4,
  "scenes": [
    {"key": "escena-01", "file": "audio/escena-01.wav", "start": 0, "duration": 1.4, "voiceDuration": 1.0},
    {"key": "escena-02", "file": "audio/escena-02.wav", "start": 1.4, "duration": 3.0, "voiceDuration": 2.0}
  ],
  "durations": {"escena-01": 1.4, "escena-02": 3.0}
}
```

## Valores por defecto

Modelo s2.1-pro-free. Idioma es-MX. En generate el formato por defecto es wav, en tts es mp3. La voz se indica por escena, en el storyboard, con --reference-id o al compilar; en ese orden manda la escena, luego el storyboard, luego la bandera y luego el valor fijado al compilar.

Para cambiar los valores por defecto de un binario sin editar código, pásalos al compilar con build.go o make build-embedded. También se pueden editar las variables al inicio de main.go y compilar con go build, pero ese binario queda sin llave.

## Comportamiento ante errores

Si la API responde 401 o 403, fishcli se detiene de inmediato y no deja archivo parcial. Ante 429 o un error 5xx, reintenta una vez después de 10 segundos. Cada escena se escribe en un archivo temporal y solo se renombra al final si la descarga salió completa.

## Probar

`go test ./...`

Las pruebas usan un servidor falso en memoria. No llaman a la API real ni necesitan llave.

## Licencia

AGPLv3. Ver LICENSE.

Copyright (C) 2026 ThowiLabs.
