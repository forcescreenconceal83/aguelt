// Package keyfile reads a local Finam secret without exposing it in diagnostics.
package keyfile

import (
	"bytes"
	"errors"
	"io"
	"os"
)

func Read(file string) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", errors.New("не удалось открыть файл ключа")
	}
	defer f.Close()
	const maxSize = 4096
	b, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	defer clear(b)
	if err != nil || len(b) > maxSize {
		return "", errors.New("ошибка чтения или неверный размер файла ключа")
	}
	key := bytes.TrimSpace(bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf}))
	if len(key) == 0 || bytes.ContainsAny(key, " \t\r\n\x00") {
		return "", errors.New("в файле должна быть одна строка с ключом")
	}
	return string(key), nil
}
