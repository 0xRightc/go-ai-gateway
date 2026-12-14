package debugutils

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"os"
)

func PrintBytesJson(data []byte) {
	jsonBytes, err := json.Marshal(jsontext.Value(data), jsontext.WithIndent("    "))
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "error marshalling(PrintBytesJson) json data error:%q", err.Error())
	}
	fmt.Println(string(jsonBytes))
}

func PrintObjectJson(obj any) {
	jsonBytes, err := json.Marshal(obj, jsontext.WithIndent("    "))
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "error marshalling(PrintObjectJson) json data error:%q", err.Error())
	}
	fmt.Println(string(jsonBytes))
}

func PrintReaderJson(r io.Reader) {
	dec := jsontext.NewDecoder(r)
	value, err := dec.ReadValue()
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "error reading(PrintReaderJson) json data error:%q", err.Error())
		return
	}

	value = value.Clone()

	err = value.Indent(jsontext.WithIndent("    "))
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "error formatting(PrintReaderJson) json data error:%q", err.Error())
		return
	}

	fmt.Println(string(value))
}

func PrintTeeReaderJson(r io.Reader) (io.Reader, func()) {
	var buf bytes.Buffer

	reader := io.TeeReader(r, &buf)

	return reader, func() {
		PrintBytesJson(buf.Bytes())
	}
}

func SaveBytes(dataBytes []byte, name string) {
	err := os.WriteFile(name, dataBytes, 0644)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "error writing(PrintPersistence) json data error:%q", err.Error())
	}
}
